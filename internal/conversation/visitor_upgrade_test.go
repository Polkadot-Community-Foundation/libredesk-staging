package conversation

import (
	"fmt"
	"testing"
	"time"

	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/dbutil"
	"github.com/abhinavxd/libredesk/internal/inbox"
	"github.com/abhinavxd/libredesk/internal/testutil"
	"github.com/abhinavxd/libredesk/internal/user"
	umodels "github.com/abhinavxd/libredesk/internal/user/models"
	"github.com/abhinavxd/libredesk/internal/ws"
	"github.com/volatiletech/null/v9"
	"github.com/zerodha/logf"
)

// A visitor only becomes a contact when an email from their address replies to a recent continuity email.
func TestVisitorUpgradeNeedsContinuityReply(t *testing.T) {
	db := testutil.NewDB(t, "visitor_upgrade")
	lo := logf.New(logf.Opts{Level: logf.FatalLevel})
	lang := testutil.NewI18n(t)
	inboxes, err := inbox.New(&lo, db, lang, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	users, err := user.New(lang, user.Opts{DB: db, Lo: &lo})
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		db: db, lo: &lo, i18n: lang, inboxStore: inboxes, userStore: users,
		wsHub: ws.NewHub(&lo, nil /** userStore **/),
	}
	if err := dbutil.ScanSQLFile("queries.sql", &m.q, db, efs); err != nil {
		t.Fatal(err)
	}
	insertID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := db.Get(&id, query, args...); err != nil {
			t.Fatal(err)
		}
		return id
	}
	chatInbox := insertID(`INSERT INTO inboxes (name, channel) VALUES ('Chat', 'livechat') RETURNING id`)
	system := insertID(`INSERT INTO users (type, email, first_name, last_name) VALUES ('agent', $1, 'System', '') RETURNING id`, umodels.SystemUserEmail)

	type conv struct {
		id, visitor int
		uuid, email string
	}
	n := 0
	newConv := func() conv {
		n++
		c := conv{email: fmt.Sprintf("victim%d@example.com", n)}
		c.visitor = insertID(`INSERT INTO users (type, email, first_name, last_name) VALUES ('visitor', $1, 'V', '') RETURNING id`, c.email)
		if err := db.QueryRow(`INSERT INTO conversations (contact_id, inbox_id, status_id)
			VALUES ($1, $2, (SELECT id FROM conversation_statuses LIMIT 1)) RETURNING id, uuid`, c.visitor, chatInbox).Scan(&c.id, &c.uuid); err != nil {
			t.Fatal(err)
		}
		return c
	}
	// continuity records a continuity email sent `ago` with the given Message-ID, as sendContinuityEmail does.
	continuity := func(c conv, sourceID string, ago time.Duration) {
		at := time.Now().Add(-ago)
		db.MustExec(`INSERT INTO conversation_messages (conversation_id, type, status, sender_id, sender_type, content, source_id, meta, created_at)
			VALUES ($1, 'outgoing', 'sent', $2, 'agent', 'unread messages', $3, '{"continuity_email": true}', $4)`, c.id, system, sourceID, at)
		db.MustExec(`UPDATE conversations SET last_continuity_email_sent_at = $2 WHERE id = $1`, c.id, at)
	}
	reply := func(c conv, from, inReplyTo string, refs ...string) *models.IncomingMessage {
		return &models.IncomingMessage{
			Contact:                     models.IncomingContact{Email: null.StringFrom(from)},
			ConversationUUIDFromReplyTo: c.uuid,
			InReplyTo:                   inReplyTo,
			References:                  refs,
		}
	}
	check := func(t *testing.T, c conv, in *models.IncomingMessage, wantUpgrade bool) {
		t.Helper()
		senderID, conversationID, _, err := m.resolveByPlusAddress(in)
		if err != nil {
			t.Fatal(err)
		}
		if conversationID != c.id {
			t.Fatalf("conversationID = %d, want %d: the reply must still thread", conversationID, c.id)
		}
		var typ string
		if err := db.Get(&typ, `SELECT type FROM users WHERE id = $1`, c.visitor); err != nil {
			t.Fatal(err)
		}
		if got := typ == umodels.UserTypeContact; got != wantUpgrade {
			t.Fatalf("upgraded = %v (type %s), want %v", got, typ, wantUpgrade)
		}
		if wantUpgrade != (senderID == c.visitor) {
			t.Fatalf("senderID = %d, visitor %d, upgraded %v", senderID, c.visitor, wantUpgrade)
		}
	}

	t.Run("forged From with no continuity email sent stays a visitor", func(t *testing.T) {
		c := newConv()
		check(t, c, reply(c, c.email, ""), false)
	})
	t.Run("forged From that doesn't cite the continuity email stays a visitor", func(t *testing.T) {
		c := newConv()
		continuity(c, c.uuid+"-1-secretAAAAA@help.example.com", time.Hour)
		check(t, c, reply(c, c.email, c.uuid+"-1-guessed@help.example.com"), false)
	})
	t.Run("continuity Message-ID from another conversation doesn't count", func(t *testing.T) {
		other, c := newConv(), newConv()
		continuity(other, other.uuid+"-1-otherBBBBBB@help.example.com", time.Hour)
		continuity(c, c.uuid+"-1-secretCCCCC@help.example.com", time.Hour)
		check(t, c, reply(c, c.email, other.uuid+"-1-otherBBBBBB@help.example.com"), false)
	})
	t.Run("reply to a continuity email older than the window stays a visitor", func(t *testing.T) {
		c := newConv()
		continuity(c, c.uuid+"-1-oldDDDDDDDD@help.example.com", upgradeWindowTTL+time.Hour)
		check(t, c, reply(c, c.email, c.uuid+"-1-oldDDDDDDDD@help.example.com"), false)
	})
	t.Run("reply from another address doesn't upgrade", func(t *testing.T) {
		c := newConv()
		continuity(c, c.uuid+"-1-secretEEEEE@help.example.com", time.Hour)
		check(t, c, reply(c, "someone@example.com", c.uuid+"-1-secretEEEEE@help.example.com"), false)
	})
	t.Run("reply citing the continuity email in In-Reply-To upgrades", func(t *testing.T) {
		c := newConv()
		continuity(c, c.uuid+"-1-secretFFFFF@help.example.com", time.Hour)
		check(t, c, reply(c, c.email, c.uuid+"-1-secretFFFFF@help.example.com"), true)
	})
	t.Run("reply citing the continuity email in References upgrades", func(t *testing.T) {
		c := newConv()
		continuity(c, c.uuid+"-1-secretGGGGG@help.example.com", time.Hour)
		check(t, c, reply(c, c.email, "unrelated@mail.example.com", "first@mail.example.com", c.uuid+"-1-secretGGGGG@help.example.com"), true)
	})
}
