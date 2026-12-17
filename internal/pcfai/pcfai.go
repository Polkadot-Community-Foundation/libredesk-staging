// Package pcfai holds PCF's additions to the AI features: agents rate AI reply drafts (good, okay, bad), and a
// report shows how much of each draft went out in the agent's reply. Its schema is created idempotently at
// startup, outside upstream's migration chain, so upstream upgrades never collide with it.
package pcfai

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/abhinavxd/libredesk/internal/stringutil"
	"github.com/jmoiron/sqlx"
	"github.com/zerodha/logf"
)

// Schema is applied on every start. Every statement must be idempotent.
const Schema = `
CREATE TABLE IF NOT EXISTS pcf_ai_drafts (
	id BIGSERIAL PRIMARY KEY,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	conversation_id BIGINT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
	agent_id BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
	draft_text TEXT NOT NULL,
	rating TEXT NULL,
	rated_at TIMESTAMPTZ NULL,
	CONSTRAINT constraint_pcf_ai_drafts_on_rating CHECK (rating IN ('good', 'okay', 'bad'))
);
CREATE INDEX IF NOT EXISTS index_pcf_ai_drafts_on_created_at ON pcf_ai_drafts (created_at);
CREATE INDEX IF NOT EXISTS index_pcf_ai_drafts_on_conversation_id ON pcf_ai_drafts (conversation_id);

-- FAQ learning can propose an update to an existing snippet instead of a new one (internal/aiagent/faq.go).
ALTER TABLE ai_faq_suggestions ADD COLUMN IF NOT EXISTS pcf_target_snippet_id INT NULL REFERENCES ai_knowledge_base(id) ON DELETE SET NULL;
ALTER TABLE ai_faq_suggestions ADD COLUMN IF NOT EXISTS pcf_previous_answer TEXT NULL;
`

const (
	// usedThreshold is the share of a draft that must survive into the reply for the draft to count as used.
	usedThreshold = 50
	// matchWindow bounds how long after a draft its agent's reply still counts as sending it.
	matchWindow = "1 day"
)

var (
	ErrInvalidRating = errors.New("invalid rating")
	ErrNotFound      = errors.New("draft not found")
	validRatings     = map[string]bool{"good": true, "okay": true, "bad": true}
)

// EnsureSchema creates or updates the PCF tables and columns.
func EnsureSchema(db *sqlx.DB) error {
	_, err := db.Exec(Schema)
	return err
}

type Manager struct {
	db *sqlx.DB
	lo *logf.Logger
}

func New(db *sqlx.DB, lo *logf.Logger) *Manager {
	return &Manager{db: db, lo: lo}
}

// RecordDraft stores a generated draft and returns its id.
func (m *Manager) RecordDraft(conversationID, agentID int, draft string) (int, error) {
	var id int
	err := m.db.Get(&id, `INSERT INTO pcf_ai_drafts (conversation_id, agent_id, draft_text) VALUES ($1, $2, $3) RETURNING id`,
		conversationID, agentID, draft)
	return id, err
}

// RateDraft records the agent's rating of their own draft; a later rating replaces an earlier one.
func (m *Manager) RateDraft(id, agentID int, rating string) error {
	if !validRatings[rating] {
		return ErrInvalidRating
	}
	res, err := m.db.Exec(`UPDATE pcf_ai_drafts SET rating = $3, rated_at = now() WHERE id = $1 AND agent_id = $2`,
		id, agentID, rating)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AgentStats is one agent's row in the report.
type AgentStats struct {
	AgentID    int    `json:"agent_id"`
	AgentName  string `json:"agent_name"`
	Drafts     int    `json:"drafts"`
	Good       int    `json:"good"`
	Okay       int    `json:"okay"`
	Bad        int    `json:"bad"`
	Sent       int    `json:"sent"`
	AvgKeptPct int    `json:"avg_kept_pct"`
	UsedPct    int    `json:"used_pct"`
}

// Stats is the draft report for a time window. Sent counts drafts followed by a reply from the same agent;
// AvgKeptPct is the average share of those drafts that survived into the reply; UsedPct is the share of them
// where at least half survived.
type Stats struct {
	Days       int          `json:"days"`
	Drafts     int          `json:"drafts"`
	Good       int          `json:"good"`
	Okay       int          `json:"okay"`
	Bad        int          `json:"bad"`
	Unrated    int          `json:"unrated"`
	Sent       int          `json:"sent"`
	AvgKeptPct int          `json:"avg_kept_pct"`
	UsedPct    int          `json:"used_pct"`
	Agents     []AgentStats `json:"agents"`
}

type draftRow struct {
	AgentID   sql.NullInt64  `db:"agent_id"`
	AgentName sql.NullString `db:"agent_name"`
	Rating    sql.NullString `db:"rating"`
	Draft     string         `db:"draft_text"`
	SentText  sql.NullString `db:"sent_text"`
}

// The reply that sent a draft: the agent's first public reply in the conversation after the draft, within the
// match window, and before that agent's next draft there (which would be the one it sent).
const statsQuery = `
SELECT d.agent_id, NULLIF(trim(concat_ws(' ', u.first_name, u.last_name)), '') AS agent_name, d.rating, d.draft_text,
	(SELECT m.text_content FROM conversation_messages m
	 WHERE m.conversation_id = d.conversation_id AND m.type = 'outgoing' AND m.sender_type = 'agent'
	   AND NOT m.private AND m.sender_id = d.agent_id
	   AND m.created_at > d.created_at AND m.created_at < d.created_at + interval '` + matchWindow + `'
	   AND NOT EXISTS (SELECT 1 FROM pcf_ai_drafts n WHERE n.conversation_id = d.conversation_id
	                   AND n.agent_id = d.agent_id AND n.created_at > d.created_at AND n.created_at < m.created_at)
	 ORDER BY m.created_at LIMIT 1) AS sent_text
FROM pcf_ai_drafts d
LEFT JOIN users u ON u.id = d.agent_id
WHERE d.created_at >= now() - make_interval(days => $1)
ORDER BY d.created_at`

// GetStats builds the report for the last days days.
func (m *Manager) GetStats(days int) (Stats, error) {
	if days < 1 || days > 365 {
		return Stats{}, fmt.Errorf("days out of range: %d", days)
	}
	var rows []draftRow
	if err := m.db.Select(&rows, statsQuery, days); err != nil {
		return Stats{}, err
	}
	return buildStats(days, rows), nil
}

type tally struct {
	stats   AgentStats
	keptSum int
	used    int
}

func (t *tally) add(r draftRow) {
	t.stats.Drafts++
	switch r.Rating.String {
	case "good":
		t.stats.Good++
	case "okay":
		t.stats.Okay++
	case "bad":
		t.stats.Bad++
	}
	if r.SentText.Valid && strings.TrimSpace(r.SentText.String) != "" {
		// The draft is markdown; render it the way the sent reply's text_content was made, so link URLs and
		// markup don't count as removed words.
		kept := KeptPercent(stringutil.HTML2Text(stringutil.Markdown2HTML(r.Draft)), r.SentText.String)
		t.stats.Sent++
		t.keptSum += kept
		if kept >= usedThreshold {
			t.used++
		}
	}
}

func (t *tally) finish() AgentStats {
	if t.stats.Sent > 0 {
		t.stats.AvgKeptPct = (t.keptSum + t.stats.Sent/2) / t.stats.Sent
		t.stats.UsedPct = (t.used*100 + t.stats.Sent/2) / t.stats.Sent
	}
	return t.stats
}

func buildStats(days int, rows []draftRow) Stats {
	total := &tally{}
	byAgent := map[int64]*tally{}
	var order []int64
	for _, r := range rows {
		total.add(r)
		key := r.AgentID.Int64
		a, ok := byAgent[key]
		if !ok {
			a = &tally{stats: AgentStats{AgentID: int(key), AgentName: r.AgentName.String}}
			byAgent[key] = a
			order = append(order, key)
		}
		a.add(r)
	}
	t := total.finish()
	s := Stats{Days: days, Drafts: t.Drafts, Good: t.Good, Okay: t.Okay, Bad: t.Bad,
		Unrated: t.Drafts - t.Good - t.Okay - t.Bad, Sent: t.Sent, AvgKeptPct: t.AvgKeptPct, UsedPct: t.UsedPct,
		Agents: make([]AgentStats, 0, len(order))}
	for _, k := range order {
		s.Agents = append(s.Agents, byAgent[k].finish())
	}
	return s
}
