package processor

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/free5gc/openapi/models"
	"github.com/free5gc/pfcp/pfcpType"
	smf_context "github.com/free5gc/smf/internal/context"
	"github.com/free5gc/smf/internal/sbi/consumer"
	"github.com/free5gc/smf/pkg/factory"
	"github.com/free5gc/util/idgenerator"
)

// #WNC LOST-RELEASE-COMPLETE/SKIP-PFCP
// fakeSmf gives the processor the SMF context and a consumer without starting the SMF. The test package
// cannot import pkg/service, because pkg/service imports this package.
type fakeSmf struct {
	consumer *consumer.Consumer
}

func (f *fakeSmf) SetLogEnable(bool)                {}
func (f *fakeSmf) SetLogLevel(string)               {}
func (f *fakeSmf) SetReportCaller(bool)             {}
func (f *fakeSmf) Start()                           {}
func (f *fakeSmf) Terminate()                       {}
func (f *fakeSmf) Context() *smf_context.SMFContext { return smf_context.GetSelf() }
func (f *fakeSmf) Config() *factory.Config          { return factory.SmfConfig }
func (f *fakeSmf) Consumer() *consumer.Consumer     { return f.consumer }

func newTestProcessor(t *testing.T) *Processor {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if smf_context.GetSelf().Ues == nil {
		smf_context.GetSelf().Ues = smf_context.InitSmfUeData()
	}
	// NewSMContext allocates a TEID. InitSmfContext normally creates the generator.
	if smf_context.TeidGenerator == nil {
		smf_context.TeidGenerator = idgenerator.NewGenerator(1, math.MaxUint32)
	}
	f := &fakeSmf{}
	c, err := consumer.NewConsumer(f)
	require.NoError(t, err)
	f.consumer = c
	p, err := NewProcessor(f)
	require.NoError(t, err)
	return p
}

// stubReleaseTunnel replaces releaseTunnel for one test. The returned counter holds how many times
// releaseSession tried to send PFCP Session Deletions.
func stubReleaseTunnel(t *testing.T) *int {
	t.Helper()
	calls := 0
	orig := releaseTunnel
	releaseTunnel = func(*smf_context.SMContext) []SendPfcpResult {
		calls++
		return []SendPfcpResult{{Status: smf_context.SessionReleaseSuccess}}
	}
	t.Cleanup(func() { releaseTunnel = orig })
	return &calls
}

// newTestSMContext builds an SM context that still holds UP SEID 0x3 for one UPF, as PSI 15 did after
// its UPF session was deleted.
func newTestSMContext(t *testing.T, psi int32, state smf_context.SMContextState) *smf_context.SMContext {
	t.Helper()
	smContext := smf_context.NewSMContext("imsi-208930000007487", psi)
	// Supi is a field of the embedded create data, which Create SM Context fills in a real run.
	smContext.SmfPduSessionSmContextCreateData = &models.SmfPduSessionSmContextCreateData{
		Supi:         "imsi-208930000007487",
		PduSessionId: psi,
	}
	smContext.PFCPContext["127.0.0.8"] = &smf_context.PFCPSessionContext{RemoteSEID: 0x3}
	smContext.SetState(state)
	t.Cleanup(func() { smf_context.RemoveSMContext(smContext.Ref) })
	return smContext
}

func smContextRemoved(ref string) func() bool {
	return func() bool { return smf_context.GetSMContextByRef(ref) == nil }
}

// #WNC LOST-RELEASE-COMPLETE/SKIP-PFCP
// The AMF's Release SM Context for a PSI in InActivePending must not send a PFCP Session Deletion, must
// answer 204 and must remove the SM context.
func TestReleaseSMContextInActivePendingSendsNoPfcp(t *testing.T) {
	p := newTestProcessor(t)
	calls := stubReleaseTunnel(t)
	smContext := newTestSMContext(t, 15, smf_context.InActivePending)
	ref := smContext.Ref

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	p.HandlePDUSessionSMContextRelease(c, models.ReleaseSmContextRequest{}, ref)

	require.Equal(t, 0, *calls, "a PFCP Session Deletion was sent for a deleted UPF session")
	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	require.Eventually(t, smContextRemoved(ref), time.Second, 10*time.Millisecond)
}

// #WNC LOST-RELEASE-COMPLETE/SKIP-PFCP
// A new Establishment Request that reuses the PSI of an SM context in InActivePending must not send a
// PFCP Session Deletion for the old context.
func TestLocalReleaseInActivePendingSendsNoPfcp(t *testing.T) {
	p := newTestProcessor(t)
	calls := stubReleaseTunnel(t)
	smContext := newTestSMContext(t, 15, smf_context.InActivePending)
	ref := smContext.Ref

	p.HandlePDUSessionSMContextLocalRelease(smContext, &models.SmfPduSessionSmContextCreateData{})

	require.Equal(t, 0, *calls, "a PFCP Session Deletion was sent for a deleted UPF session")
	require.Eventually(t, smContextRemoved(ref), time.Second, 10*time.Millisecond)
}

// #WNC LOST-RELEASE-COMPLETE/SKIP-PFCP
// Only InActivePending skips the deletion. In every other state the UPF session may still exist.
func TestUpfSessionAlreadyDeleted(t *testing.T) {
	cases := []struct {
		state smf_context.SMContextState
		want  bool
	}{
		{smf_context.InActivePending, true},
		{smf_context.Active, false},
		{smf_context.ActivePending, false},
		{smf_context.ModificationPending, false},
		{smf_context.InActive, false},
	}
	for _, tc := range cases {
		t.Run(tc.state.String(), func(t *testing.T) {
			smContext := newTestSMContext(t, 15, tc.state)
			require.Equal(t, tc.want, upfSessionAlreadyDeleted(smContext))
		})
	}
}

// #WNC LOST-RELEASE-COMPLETE/SKIP-PFCP
// A Release SM Context for an Active PDU session still deletes its UPF session, as before the change.
func TestReleaseSMContextActiveStillSendsPfcp(t *testing.T) {
	p := newTestProcessor(t)
	calls := stubReleaseTunnel(t)
	smContext := newTestSMContext(t, 16, smf_context.Active)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	p.HandlePDUSessionSMContextRelease(c, models.ReleaseSmContextRequest{}, smContext.Ref)

	require.Equal(t, 1, *calls)
	require.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestStaleUpSeids(t *testing.T) {
	smContext := newTestSMContext(t, 15, smf_context.InActivePending)
	smContext.PFCPContext["127.0.0.9"] = &smf_context.PFCPSessionContext{RemoteSEID: 0x1a}
	require.Equal(t, "127.0.0.8=0x3,127.0.0.9=0x1a", staleUpSeids(smContext))
}

// #WNC LOST-RELEASE-COMPLETE/NOT-FOUND
// "Session context not found" counts as a successful release and is flagged for the warning log.
func TestDeletionStatus(t *testing.T) {
	cases := []struct {
		name         string
		cause        *pfcpType.Cause
		wantStatus   smf_context.PFCPSessionResponseStatus
		wantNotFound bool
	}{
		{"request accepted", &pfcpType.Cause{CauseValue: pfcpType.CauseRequestAccepted},
			smf_context.SessionReleaseSuccess, false},
		{"session context not found", &pfcpType.Cause{CauseValue: pfcpType.CauseSessionContextNotFound},
			smf_context.SessionReleaseSuccess, true},
		{"request rejected", &pfcpType.Cause{CauseValue: pfcpType.CauseRequestRejected},
			smf_context.SessionReleaseFailed, false},
		{"no cause", nil, smf_context.SessionReleaseFailed, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, notFound := deletionStatus(tc.cause)
			require.Equal(t, tc.wantStatus, status)
			require.Equal(t, tc.wantNotFound, notFound)
		})
	}
}

// #WNC LOST-RELEASE-COMPLETE/T3592-UNLOCK
// An N1N2MessageTransfer error during a T3592 resend must not leave SMLock held. An empty
// CommunicationClientApiPrefix makes N1N2MessageTransfer fail at once with "client is nil".
func TestResendReleaseCommandUnlocksOnTransferError(t *testing.T) {
	p := newTestProcessor(t)
	smContext := newTestSMContext(t, 15, smf_context.InActivePending)
	smContext.CommunicationClientApiPrefix = ""

	p.resendReleaseCommand(context.Background(), smContext, models.N1N2MessageTransferRequest{})

	require.True(t, smContext.SMLock.TryLock(), "SMLock is still held after an N1N2MessageTransfer error")
	smContext.SMLock.Unlock()
}

// #WNC LOST-RELEASE-COMPLETE/T3592-LAST-EXPIRY
// The last T3592 expiry must release the SM context locally (TS 24.501 clause 6.3.3.5), because the AMF
// does not ask the SMF to release it after the RELEASED notification.
func TestLastT3592ExpiryReleasesSMContext(t *testing.T) {
	p := newTestProcessor(t)
	smContext := newTestSMContext(t, 15, smf_context.InActivePending)
	ref := smContext.Ref

	p.releaseOnLastT3592Expiry(smContext)

	require.Eventually(t, smContextRemoved(ref), time.Second, 10*time.Millisecond,
		"the SM context is still in the SMF after the last T3592 expiry")
	require.True(t, smContext.CheckState(smf_context.InActive))
	require.Nil(t, smContext.T3592)
}
