package conversation

import (
	"testing"
	"time"

	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/dbutil"
	"github.com/abhinavxd/libredesk/internal/inbox"
	"github.com/abhinavxd/libredesk/internal/testutil"
	"github.com/jmoiron/sqlx"
	"github.com/zerodha/logf"
)

func TestFloodCheck(t *testing.T) {
	db := testutil.NewDB(t, "flood_check")
	lo := logf.New(logf.Opts{})
	m := &Manager{lo: &lo}
	if err := dbutil.ScanSQLFile("queries.sql", &m.q, db, efs); err != nil {
		t.Fatal(err)
	}
	emailInbox := mustID(t, db, `INSERT INTO inboxes (name, channel) VALUES ('Email', 'email') RETURNING id`)
	chatInbox := mustID(t, db, `INSERT INTO inboxes (name, channel) VALUES ('Chat', 'livechat') RETURNING id`)
	base := time.Now().Add(-30 * 24 * time.Hour)

	newContact := func() int {
		return mustID(t, db, `INSERT INTO users (type, first_name, last_name) VALUES ('contact', 'C', '') RETURNING id`)
	}
	// conv inserts a conversation at base+at with one incoming message and returns it as floodCheck sees it.
	conv := func(contact, inboxID int, channel string, at time.Duration, subject, body string) models.Conversation {
		var c models.Conversation
		if err := db.Get(&c, `INSERT INTO conversations (contact_id, inbox_id, status_id, subject, created_at)
			VALUES ($1, $2, (SELECT id FROM conversation_statuses LIMIT 1), $3, $4) RETURNING id, uuid, reference_number`,
			contact, inboxID, subject, base.Add(at)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO conversation_messages (conversation_id, type, status, sender_id, sender_type, content, created_at)
			VALUES ($1, 'incoming', 'received', $2, 'contact', $3, $4)`, c.ID, contact, body, base.Add(at)); err != nil {
			t.Fatal(err)
		}
		c.ContactID, c.InboxChannel = contact, channel
		return c
	}
	email := func(contact int, at time.Duration, subject, body string) models.Conversation {
		return conv(contact, emailInbox, inbox.ChannelEmail, at, subject, body)
	}
	check := func(t *testing.T, c models.Conversation, wantReason, wantRef string) {
		t.Helper()
		reason, ref := m.floodCheck(c)
		if reason != wantReason || ref != wantRef {
			t.Fatalf("floodCheck = (%q, %q), want (%q, %q)", reason, ref, wantReason, wantRef)
		}
	}

	t.Run("first message is processed", func(t *testing.T) {
		check(t, email(newContact(), 0, "Help", "<p>My app crashes</p>"), "", "")
	})
	t.Run("same subject and body is a duplicate of the earliest", func(t *testing.T) {
		c := newContact()
		first := email(c, 0, "Urgent Report", "<p>Please check this channel</p>")
		email(c, time.Minute, "Urgent Report", "<p>Please check this channel</p>")
		// Case, whitespace and markup differences don't matter.
		check(t, email(c, 2*time.Minute, "  urgent   REPORT ", "<div>please check\n this channel</div>"), FloodTagDuplicate, first.ReferenceNumber)
	})
	t.Run("same subject with a new body is processed", func(t *testing.T) {
		c := newContact()
		email(c, 0, "Polkadot app", "<p>It does not open</p>")
		check(t, email(c, time.Hour, "Polkadot app", "<p>Here is my phone model</p>"), "", "")
	})
	t.Run("same body with a new subject is processed", func(t *testing.T) {
		c := newContact()
		email(c, 0, "Question", "<p>Hello</p>")
		check(t, email(c, time.Hour, "Another question", "<p>Hello</p>"), "", "")
	})
	t.Run("empty bodies are never duplicates", func(t *testing.T) {
		c := newContact()
		email(c, 0, "", "")
		check(t, email(c, time.Minute, "", "<p> </p>"), "", "")
	})
	t.Run("another contact's identical mail is processed", func(t *testing.T) {
		email(newContact(), 0, "Report", "<p>Same text</p>")
		check(t, email(newContact(), time.Minute, "Report", "<p>Same text</p>"), "", "")
	})
	t.Run("identical mail after the window is processed", func(t *testing.T) {
		c := newContact()
		email(c, 0, "Monthly", "<p>Still broken</p>")
		check(t, email(c, floodDuplicateWindow+time.Hour, "Monthly", "<p>Still broken</p>"), "", "")
	})
	t.Run("burst: fourth in an hour is processed, fifth is suppressed", func(t *testing.T) {
		c := newContact()
		for i, s := range []string{"a", "b", "c"} {
			email(c, time.Duration(i)*time.Minute, s, "<p>"+s+"</p>")
		}
		check(t, email(c, 3*time.Minute, "d", "<p>d</p>"), "", "")
		check(t, email(c, 4*time.Minute, "e", "<p>e</p>"), FloodTagBurst, "")
	})
	t.Run("conversations spread over more than an hour are not a burst", func(t *testing.T) {
		c := newContact()
		for i := range 5 {
			s := string(rune('a' + i))
			email(c, time.Duration(i)*20*time.Minute, s, "<p>"+s+"</p>")
		}
		check(t, email(c, 100*time.Minute, "f", "<p>f</p>"), "", "")
	})
	t.Run("non-email conversations are never checked", func(t *testing.T) {
		c := newContact()
		conv(c, chatInbox, inbox.ChannelLiveChat, 0, "Hi", "<p>Hi</p>")
		check(t, conv(c, chatInbox, inbox.ChannelLiveChat, time.Minute, "Hi", "<p>Hi</p>"), "", "")
	})
}

func mustID(t *testing.T, db *sqlx.DB, query string) int {
	t.Helper()
	var id int
	if err := db.Get(&id, query); err != nil {
		t.Fatal(err)
	}
	return id
}
