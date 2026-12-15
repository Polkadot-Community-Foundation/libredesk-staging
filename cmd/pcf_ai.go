package main

import (
	"errors"
	"strconv"

	aimodels "github.com/abhinavxd/libredesk/internal/ai/models"
	amodels "github.com/abhinavxd/libredesk/internal/auth/models"
	"github.com/abhinavxd/libredesk/internal/envelope"
	"github.com/abhinavxd/libredesk/internal/pcfai"
	"github.com/valyala/fasthttp"
	"github.com/zerodha/fastglue"
)

// aiDraftResponse is a generated reply plus the id the agent rates it by (0 when it wasn't recorded).
type aiDraftResponse struct {
	aimodels.AgentRunResult
	DraftID int `json:"draft_id,omitempty"`
}

// recordAIDraft stores a draft for ratings and the usage report; a failure only loses the stats.
func recordAIDraft(app *App, conversationID, agentID int, draft string) int {
	id, err := app.pcfAI.RecordDraft(conversationID, agentID, draft)
	if err != nil {
		app.lo.Error("error recording ai draft", "conversation_id", conversationID, "error", err)
		return 0
	}
	return id
}

type rateAIDraftReq struct {
	Rating string `json:"rating"`
}

// handleRateAIDraft records the agent's good / okay / bad rating of their own draft.
func handleRateAIDraft(r *fastglue.Request) error {
	var (
		app = r.Context.(*App)
		req rateAIDraftReq
	)
	id, err := strconv.Atoi(r.RequestCtx.UserValue("id").(string))
	if err != nil || id <= 0 {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("globals.messages.somethingWentWrong"), nil, envelope.InputError)
	}
	if err := r.Decode(&req, "json"); err != nil {
		return sendErrorEnvelope(r, envelope.NewError(envelope.InputError, app.i18n.T("errors.parsingRequest"), nil))
	}
	auser := r.RequestCtx.UserValue("user").(amodels.User)
	switch err := app.pcfAI.RateDraft(id, auser.ID, req.Rating); {
	case errors.Is(err, pcfai.ErrInvalidRating):
		return sendErrorEnvelope(r, envelope.NewError(envelope.InputError, app.i18n.T("errors.parsingRequest"), nil))
	case errors.Is(err, pcfai.ErrNotFound):
		return sendErrorEnvelope(r, envelope.NewError(envelope.NotFoundError, app.i18n.T("globals.messages.notFound"), nil))
	case err != nil:
		app.lo.Error("error rating ai draft", "id", id, "error", err)
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	return r.SendEnvelope(true)
}

// handleGetAIDraftStats returns ratings and how much of the drafts went out, over ?days= (default 30).
func handleGetAIDraftStats(r *fastglue.Request) error {
	app := r.Context.(*App)
	days := 30
	if v := string(r.RequestCtx.QueryArgs().Peek("days")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return sendErrorEnvelope(r, envelope.NewError(envelope.InputError, app.i18n.T("errors.parsingRequest"), nil))
		}
		days = n
	}
	stats, err := app.pcfAI.GetStats(days)
	if err != nil {
		app.lo.Error("error building ai draft stats", "error", err)
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	return r.SendEnvelope(stats)
}
