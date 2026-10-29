package processor

import (
	"fmt"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"

	"github.com/free5gc/nas/nasMessage"
	"github.com/free5gc/openapi/models"
	smf_context "github.com/free5gc/smf/internal/context"
	"github.com/free5gc/smf/internal/logger"
	"github.com/free5gc/smf/pkg/factory"
)

// #WNC PDU-DROP/API
// PduDropSnssai uses a pointer for Sst, so a missing sst can be told apart from sst 0.
type PduDropSnssai struct {
	Sst *int32 `json:"sst"`
	Sd  string `json:"sd,omitempty"`
}

// #WNC PDU-DROP/API
// PduDropRequest is the body of POST /nsmf-oam/v1/pdu-drop.
// The pointer fields are optional; buildDropEntry fills in the defaults.
type PduDropRequest struct {
	Mode           smf_context.DropMode `json:"mode"`
	Dnn            string               `json:"dnn"`
	Snssai         *PduDropSnssai       `json:"snssai"`
	Supi           string               `json:"supi,omitempty"`
	ReleaseCause   *int                 `json:"releaseCause,omitempty"`
	RejectCause    *int                 `json:"rejectCause,omitempty"`
	BackoffSeconds *int64               `json:"backoffSeconds,omitempty"`
}

// #WNC PDU-DROP/API
// PduDropSessionResult reports what a drop did to one PDU session.
type PduDropSessionResult struct {
	Supi         string `json:"supi"`
	PduSessionId int32  `json:"pduSessionId"`
	Result       string `json:"result"`
}

// #WNC PDU-DROP/API
// PduDropResponse is the body of the 201 answer to POST /pdu-drop.
type PduDropResponse struct {
	*smf_context.DropEntry
	Affected []PduDropSessionResult `json:"affected"`
	Skipped  []PduDropSessionResult `json:"skipped"`
}

// #WNC PDU-DROP/API
// pduDropMaxBackoffSeconds is the longest GPRS timer 3 duration: 31 steps of 320 hours.
const pduDropMaxBackoffSeconds = 31 * 1152000

var pduDropSdPattern = regexp.MustCompile(`^[0-9A-Fa-f]{6}$`)

// #WNC PDU-DROP/API
// pduDropKnownModes lists every mode name the API accepts.
// A known mode that has no handler yet gets 501 Not Implemented.
var pduDropKnownModes = map[smf_context.DropMode]bool{
	smf_context.DropModeGraceful:  true,
	smf_context.DropModeBlackhole: true,
	smf_context.DropModeSilent:    true,
}

// #WNC PDU-DROP/API
// buildDropEntry checks the request and turns it into a drop entry.
// A non-empty string is the reason for a 400 answer, and the entry is then nil.
func buildDropEntry(req *PduDropRequest) (*smf_context.DropEntry, string) {
	if req.Mode == "" {
		return nil, "mode is required"
	}
	if req.Dnn == "" {
		return nil, "dnn is required"
	}
	if req.Snssai == nil || req.Snssai.Sst == nil {
		return nil, "snssai.sst is required"
	}
	if *req.Snssai.Sst < 0 || *req.Snssai.Sst > 255 {
		return nil, "snssai.sst must be 0-255"
	}
	if req.Snssai.Sd != "" && !pduDropSdPattern.MatchString(req.Snssai.Sd) {
		return nil, "snssai.sd must be 6 hex digits"
	}
	releaseCause, reason := pduDropCause(req.ReleaseCause, nasMessage.Cause5GSMRegularDeactivation, "releaseCause")
	if reason != "" {
		return nil, reason
	}
	rejectCause, reason := pduDropCause(req.RejectCause, nasMessage.Cause5GSMInsufficientResources, "rejectCause")
	if reason != "" {
		return nil, reason
	}
	var backoffSeconds int64
	if req.BackoffSeconds != nil {
		backoffSeconds = *req.BackoffSeconds
	}
	if backoffSeconds < 0 || backoffSeconds > pduDropMaxBackoffSeconds {
		return nil, fmt.Sprintf("backoffSeconds must be 0-%d", pduDropMaxBackoffSeconds)
	}
	backoff := smf_context.EncodeGPRSTimer3(uint32(backoffSeconds))
	return &smf_context.DropEntry{
		Mode: req.Mode,
		Selector: smf_context.DropSelector{
			Dnn:    req.Dnn,
			Snssai: models.Snssai{Sst: *req.Snssai.Sst, Sd: req.Snssai.Sd},
			Supi:   req.Supi,
		},
		ReleaseCause:          releaseCause,
		RejectCause:           rejectCause,
		Backoff:               backoff,
		EncodedBackoffSeconds: backoff.Seconds(),
	}, ""
}

// #WNC PDU-DROP/API
// pduDropCause returns def when the request leaves the cause out.
func pduDropCause(value *int, def uint8, name string) (uint8, string) {
	if value == nil {
		return def, ""
	}
	if *value < 0 || *value > 255 {
		return 0, name + " must be 0-255"
	}
	return uint8(*value), ""
}

// #WNC PDU-DROP/API
// pduDropProblem logs the reason and answers with ProblemDetails.
func pduDropProblem(c *gin.Context, status int, detail string) {
	logger.PduSessLog.Warnf("#WNC PDU-DROP/API status=%d %s", status, detail)
	c.JSON(status, models.ProblemDetails{
		Title:  http.StatusText(status),
		Status: int32(status),
		Detail: detail,
	})
}

// #WNC PDU-DROP/API
// pduDropMode is the work that one drop mode does.
// Step 1 of the feature ships graceful. Steps 2 and 3 add blackhole and silent as new types,
// and add one case each to Processor.pduDropMode.
type pduDropMode interface {
	// Apply runs when the entry is created, once for each matching session.
	// The caller holds smContext.SMLock.
	Apply(smContext *smf_context.SMContext, entry *smf_context.DropEntry) (result string, err error)
	// Restore runs when the entry is deleted, before the entry leaves the drop list.
	Restore(entry *smf_context.DropEntry) error
	// RejectOnCreate reports whether a new PDU session that matches the entry is rejected.
	RejectOnCreate() bool
}

// #WNC PDU-DROP/API
// pduDropMode returns the handler for a mode, or nil when the mode has no handler yet.
func (p *Processor) pduDropMode(mode smf_context.DropMode) pduDropMode {
	switch mode {
	case smf_context.DropModeGraceful:
		return &gracefulDropMode{p: p}
	}
	return nil
}

// #WNC PDU-DROP/GRACEFUL-RELEASE
// gracefulDropMode sends a PDU Session Release Command, and then rejects the UE's retries until restore.
type gracefulDropMode struct {
	p *Processor
}

// #WNC PDU-DROP/GRACEFUL-RELEASE
// Apply deletes the PFCP session on the UPF, and then runs the same release steps as
// releaseAllResourcesOfUPF, with the entry's cause and back-off.
func (m *gracefulDropMode) Apply(
	smContext *smf_context.SMContext, entry *smf_context.DropEntry,
) (string, error) {
	// #WNC PDU-DROP/GRACEFUL-RELEASE
	// releaseAllResourcesOfUPF sends no PFCP Session Deletion because its UPF is already gone. The drop
	// keeps the UPF, so the session is deleted there first, as in TS 23.502 4.3.4.2 step 1b. Without this,
	// the UPF kept an orphan session, its next Session Report got SEID 0 back from the SMF, and in live
	// test10 that answer crashed the UPF.
	if status := releaseSession(smContext); status != smf_context.SessionReleaseSuccess {
		smContext.SetState(smf_context.Active)
		err := fmt.Errorf("PFCP Session Deletion failed with status %s", status)
		smContext.Log.Errorf("#WNC PDU-DROP/GRACEFUL-RELEASE dropId=%s release failed, "+
			"no Release Command sent: %v", entry.DropId, err)
		return "release-failed", err
	}
	m.p.ReleaseChargingSession(smContext)
	smContext.Log.Infof("#WNC PDU-DROP/GRACEFUL-RELEASE dropId=%s PFCP session deleted on the UPF", entry.DropId)

	needToSendNotify, removeContext := m.p.requestAMFToReleasePDUResources(
		smContext, entry.ReleaseCause, entry.Backoff)
	if needToSendNotify {
		m.p.SendReleaseNotification(smContext)
	}
	if removeContext {
		m.p.RemoveSMContextFromAllNF(smContext, false)
		smContext.Log.Infof("#WNC PDU-DROP/GRACEFUL-RELEASE dropId=%s released, UE is CM-IDLE", entry.DropId)
		return "released-ue-idle", nil
	}
	if smContext.CheckState(smf_context.InActivePending) {
		smContext.Log.Infof("#WNC PDU-DROP/GRACEFUL-RELEASE dropId=%s release command sent, cause=%d",
			entry.DropId, entry.ReleaseCause)
		return "release-initiated", nil
	}
	err := fmt.Errorf("SM context state is %s after N1N2MessageTransfer", smContext.State())
	smContext.Log.Errorf("#WNC PDU-DROP/GRACEFUL-RELEASE dropId=%s release failed: %v", entry.DropId, err)
	return "release-failed", err
}

// #WNC PDU-DROP/GRACEFUL-RELEASE
// Restore has nothing to undo. Removing the entry lets the UE's next retry succeed.
func (m *gracefulDropMode) Restore(*smf_context.DropEntry) error {
	return nil
}

// #WNC PDU-DROP/GRACEFUL-RELEASE
func (m *gracefulDropMode) RejectOnCreate() bool {
	return true
}

// #WNC PDU-DROP/API
// HandleCreatePduDrop stores a drop entry and applies its mode to every matching session.
func (p *Processor) HandleCreatePduDrop(c *gin.Context, req PduDropRequest) {
	entry, reason := buildDropEntry(&req)
	if reason != "" {
		pduDropProblem(c, http.StatusBadRequest, reason)
		return
	}
	if !pduDropKnownModes[entry.Mode] {
		pduDropProblem(c, http.StatusBadRequest, fmt.Sprintf("unknown mode %q", entry.Mode))
		return
	}
	mode := p.pduDropMode(entry.Mode)
	if mode == nil {
		pduDropProblem(c, http.StatusNotImplemented, fmt.Sprintf("mode %q is not implemented yet", entry.Mode))
		return
	}
	if conflictId, added := smf_context.GetDropRegistry().Add(entry); !added {
		pduDropProblem(c, http.StatusConflict,
			"an entry with the same mode and selector already exists: dropId="+conflictId)
		return
	}
	logger.PduSessLog.Infof("#WNC PDU-DROP/REGISTRY added dropId=%s mode=%s dnn=%s sst=%d sd=%q supi=%q",
		entry.DropId, entry.Mode, entry.Selector.Dnn, entry.Selector.Snssai.Sst,
		entry.Selector.Snssai.Sd, entry.Selector.Supi)

	rsp := PduDropResponse{
		DropEntry: entry,
		Affected:  []PduDropSessionResult{},
		Skipped:   []PduDropSessionResult{},
	}
	for _, smContext := range smf_context.SMContextsMatching(entry.Selector) {
		result, applied := p.applyPduDrop(mode, smContext, entry)
		if applied {
			rsp.Affected = append(rsp.Affected, result)
		} else {
			rsp.Skipped = append(rsp.Skipped, result)
		}
	}
	c.Header("Location", factory.SmfOamUriPrefix+"/pdu-drop/"+entry.DropId)
	c.JSON(http.StatusCreated, rsp)
}

// #WNC PDU-DROP/API
// applyPduDrop runs the mode on one session when the session is in a state that
// releaseAllResourcesOfUPF also releases. Any other state is reported as skipped.
func (p *Processor) applyPduDrop(
	mode pduDropMode, smContext *smf_context.SMContext, entry *smf_context.DropEntry,
) (PduDropSessionResult, bool) {
	smContext.SMLock.Lock()
	defer smContext.SMLock.Unlock()
	result := PduDropSessionResult{Supi: smContext.Supi, PduSessionId: smContext.PDUSessionID}
	switch smContext.State() {
	case smf_context.Active, smf_context.ModificationPending, smf_context.PFCPModification:
	default:
		result.Result = "state=" + smContext.State().String()
		return result, false
	}
	result.Result, _ = mode.Apply(smContext, entry)
	return result, true
}

// #WNC PDU-DROP/API
// HandleListPduDrop answers with every drop entry, oldest first.
func (p *Processor) HandleListPduDrop(c *gin.Context) {
	c.JSON(http.StatusOK, smf_context.GetDropRegistry().List())
}

// #WNC PDU-DROP/RESTORE
// HandleDeletePduDrop runs the mode's restore step and removes the entry.
func (p *Processor) HandleDeletePduDrop(c *gin.Context, dropId string) {
	registry := smf_context.GetDropRegistry()
	entry := registry.Get(dropId)
	if entry == nil {
		pduDropProblem(c, http.StatusNotFound, "no drop entry with dropId="+dropId)
		return
	}
	if mode := p.pduDropMode(entry.Mode); mode != nil {
		if err := mode.Restore(entry); err != nil {
			pduDropProblem(c, http.StatusInternalServerError, "restore failed: "+err.Error())
			return
		}
	}
	registry.Remove(dropId)
	logger.PduSessLog.Infof("#WNC PDU-DROP/RESTORE removed dropId=%s mode=%s", dropId, entry.Mode)
	c.Status(http.StatusNoContent)
	c.Writer.WriteHeaderNow()
}

// #WNC PDU-DROP/REJECT
// pduDropRejectEntry returns the oldest drop entry that blocks this new PDU session, or nil.
func (p *Processor) pduDropRejectEntry(smContext *smf_context.SMContext) *smf_context.DropEntry {
	return smf_context.GetDropRegistry().Match(smContext.Supi, smContext.Dnn, smContext.SNssai,
		func(e *smf_context.DropEntry) bool {
			mode := p.pduDropMode(e.Mode)
			return mode != nil && mode.RejectOnCreate()
		})
}
