package conversation

import (
	"fmt"
	"html"
	"time"

	amodels "github.com/abhinavxd/libredesk/internal/automation/models"
	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/inbox"
	mmodels "github.com/abhinavxd/libredesk/internal/media/models"
	"github.com/volatiletech/null/v9"
)

// Flood guard: a new email conversation that repeats an earlier one from the same contact, or arrives in a burst
// from it, skips the new-conversation automation rules, so it gets no assignment, auto-reply or notification.
const (
	floodDuplicateWindow = 7 * 24 * time.Hour
	floodBurstWindow     = time.Hour
	floodBurstLimit      = 5 // the contact's 5th new conversation within floodBurstWindow, and later ones, are suppressed

	FloodTagDuplicate = "duplicate"
	FloodTagBurst     = "possible-spam"
)

type floodSignals struct {
	DuplicateOf null.String `db:"duplicate_of"`
	RecentCount int         `db:"recent_count"`
}

// floodCheck returns why conv should skip automations (a Flood tag, or "" if it shouldn't) and, for a duplicate,
// the reference number of the earlier conversation. Errors fail open: the conversation is processed normally.
func (m *Manager) floodCheck(conv models.Conversation) (reason, ref string) {
	if conv.InboxChannel != inbox.ChannelEmail {
		return "", ""
	}
	var s floodSignals
	if err := m.q.GetFloodSignals.Get(&s, conv.ID, pgInterval(floodDuplicateWindow), pgInterval(floodBurstWindow)); err != nil {
		m.lo.Error("error checking flood signals, processing conversation normally", "conversation_uuid", conv.UUID, "error", err)
		return "", ""
	}
	if s.DuplicateOf.Valid {
		return FloodTagDuplicate, s.DuplicateOf.String
	}
	if s.RecentCount >= floodBurstLimit-1 {
		return FloodTagBurst, ""
	}
	return "", ""
}

// suppressForFlood tags conv and leaves a private note saying why automations were skipped. A duplicate is also
// closed (not resolved, which would send a CSAT survey); a burst stays open and unassigned for an agent to check.
func (m *Manager) suppressForFlood(conv models.Conversation, reason, ref string) {
	m.lo.Info("flood guard suppressed automations", "reason", reason, "conversation_uuid", conv.UUID,
		"contact_id", conv.ContactID, "duplicate_of", ref)

	system, err := m.userStore.GetSystemUser()
	if err != nil {
		m.lo.Error("flood guard: error fetching system user", "conversation_uuid", conv.UUID, "error", err)
		return
	}
	if err := m.SetConversationTags(conv.UUID, amodels.ActionAddTags, []string{reason}, system); err != nil {
		m.lo.Error("flood guard: error tagging conversation", "conversation_uuid", conv.UUID, "error", err)
	}

	note := fmt.Sprintf("Automations skipped: this contact opened %d or more conversations within %d minutes.",
		floodBurstLimit, int(floodBurstWindow.Minutes()))
	if reason == FloodTagDuplicate {
		note = fmt.Sprintf("Automations skipped: this is the same message as #%s from this contact.", ref)
	}
	if _, err := m.SendPrivateNote([]mmodels.Media{}, system.ID, conv.UUID, "<p>"+html.EscapeString(note)+"</p>", nil); err != nil {
		m.lo.Error("flood guard: error adding private note", "conversation_uuid", conv.UUID, "error", err)
	}

	if reason == FloodTagDuplicate {
		if err := m.UpdateConversationStatus(conv.UUID, 0, models.StatusClosed, "", system); err != nil {
			m.lo.Error("flood guard: error closing duplicate conversation", "conversation_uuid", conv.UUID, "error", err)
		}
	}
}

func pgInterval(d time.Duration) string {
	return fmt.Sprintf("%d seconds", int64(d.Seconds()))
}
