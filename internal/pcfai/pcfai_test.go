package pcfai

import (
	"database/sql"
	"testing"

	"github.com/abhinavxd/libredesk/internal/stringutil"
)

func TestKeptPercent(t *testing.T) {
	cases := []struct {
		name        string
		draft, sent string
		want        int
	}{
		{"sent as is", "Hello, the **app** needs Android 10.", "Hello the app needs Android 10", 100},
		{"text added", "Hello, try again later.", "Hello, sorry for the wait. Please try again later today.", 100},
		{"half removed", "one two three four", "one two", 50},
		{"rewritten", "Hello, restart the app.", "Hi there, please reinstall it.", 0},
		{"reordered counts once", "a b c d", "d c b a", 25},
		{"empty draft", "", "anything", 0},
		{"empty reply", "a b", "", 0},
	}
	for _, c := range cases {
		if got := KeptPercent(c.draft, c.sent); got != c.want {
			t.Errorf("%s: KeptPercent = %d, want %d", c.name, got, c.want)
		}
	}
}

func row(agent int64, name, rating, draft, sent string) draftRow {
	r := draftRow{AgentID: sql.NullInt64{Int64: agent, Valid: true}, AgentName: sql.NullString{String: name, Valid: true}, Draft: draft}
	if rating != "" {
		r.Rating = sql.NullString{String: rating, Valid: true}
	}
	if sent != "" {
		r.SentText = sql.NullString{String: sent, Valid: true}
	}
	return r
}

func TestBuildStats(t *testing.T) {
	s := buildStats(30, []draftRow{
		row(1, "Ana", "good", "one two three four", "one two three four"), // 100%, used
		row(1, "Ana", "bad", "one two three four", "four"),                // 25%, not used
		row(2, "Bo", "", "one two", ""),                                   // not sent
		row(2, "Bo", "okay", "one two", "one two"),                        // 100%, used
	})
	if s.Drafts != 4 || s.Good != 1 || s.Okay != 1 || s.Bad != 1 || s.Unrated != 1 || s.Sent != 3 {
		t.Fatalf("counts wrong: %+v", s)
	}
	if s.AvgKeptPct != 75 || s.UsedPct != 67 {
		t.Fatalf("avg kept %d used %d, want 75 and 67", s.AvgKeptPct, s.UsedPct)
	}
	if len(s.Agents) != 2 || s.Agents[0].AgentName != "Ana" || s.Agents[0].AvgKeptPct != 63 || s.Agents[0].UsedPct != 50 {
		t.Fatalf("agent rows wrong: %+v", s.Agents)
	}
	if s.Agents[1].Sent != 1 || s.Agents[1].AvgKeptPct != 100 {
		t.Fatalf("agent 2 wrong: %+v", s.Agents[1])
	}
}

func TestRateDraftRejectsUnknownRating(t *testing.T) {
	if err := (&Manager{}).RateDraft(1, 1, "great"); err != ErrInvalidRating {
		t.Fatalf("got %v, want ErrInvalidRating", err)
	}
}

func TestBuildStatsIgnoresMarkdownLinks(t *testing.T) {
	draft := "Hello, see **the guide** at [Back up your account](https://help.example.com/en/articles/back-up-your-account) for the steps."
	sent := stringutil.HTML2Text(stringutil.Markdown2HTML(draft))
	s := buildStats(30, []draftRow{row(1, "Ana", "", draft, sent)})
	if s.AvgKeptPct != 100 || s.UsedPct != 100 {
		t.Fatalf("draft sent unchanged scored kept %d used %d, want 100", s.AvgKeptPct, s.UsedPct)
	}
}
