package processor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/free5gc/openapi/models"
	smf_context "github.com/free5gc/smf/internal/context"
)

func intPtr(v int) *int {
	return &v
}

func int32Ptr(v int32) *int32 {
	return &v
}

func int64Ptr(v int64) *int64 {
	return &v
}

// #WNC PDU-DROP/API
// pduDropTestRequest uses a DNN that no SM context in the test binary uses,
// so HandleCreatePduDrop finds no session and never calls the AMF.
func pduDropTestRequest() PduDropRequest {
	return PduDropRequest{
		Mode:   smf_context.DropModeGraceful,
		Dnn:    "pdu-drop-unit-test",
		Snssai: &PduDropSnssai{Sst: int32Ptr(1), Sd: "000001"},
	}
}

// #WNC PDU-DROP/API
func TestBuildDropEntryDefaults(t *testing.T) {
	req := pduDropTestRequest()
	entry, reason := buildDropEntry(&req)
	require.Empty(t, reason)
	require.Equal(t, uint8(36), entry.ReleaseCause)
	require.Equal(t, uint8(26), entry.RejectCause)
	require.Nil(t, entry.Backoff)
	require.Equal(t, uint32(0), entry.EncodedBackoffSeconds)
	require.Equal(t, "000001", entry.Selector.Snssai.Sd)
}

// #WNC PDU-DROP/API
func TestBuildDropEntryBackoffIsRoundedUp(t *testing.T) {
	req := pduDropTestRequest()
	req.BackoffSeconds = int64Ptr(63)
	entry, reason := buildDropEntry(&req)
	require.Empty(t, reason)
	require.Equal(t, uint32(90), entry.EncodedBackoffSeconds)
}

// #WNC PDU-DROP/API
func TestBuildDropEntryRejectsBadInput(t *testing.T) {
	cases := []struct {
		name   string
		change func(r *PduDropRequest)
	}{
		{"no mode", func(r *PduDropRequest) { r.Mode = "" }},
		{"no dnn", func(r *PduDropRequest) { r.Dnn = "" }},
		{"no snssai", func(r *PduDropRequest) { r.Snssai = nil }},
		{"no sst", func(r *PduDropRequest) { r.Snssai.Sst = nil }},
		{"sst too big", func(r *PduDropRequest) { r.Snssai.Sst = int32Ptr(256) }},
		{"sd not 6 hex digits", func(r *PduDropRequest) { r.Snssai.Sd = "12" }},
		{"releaseCause too big", func(r *PduDropRequest) { r.ReleaseCause = intPtr(300) }},
		{"rejectCause negative", func(r *PduDropRequest) { r.RejectCause = intPtr(-1) }},
		{"backoff negative", func(r *PduDropRequest) { r.BackoffSeconds = int64Ptr(-1) }},
		{"backoff too big", func(r *PduDropRequest) { r.BackoffSeconds = int64Ptr(pduDropMaxBackoffSeconds + 1) }},
	}
	for _, tc := range cases {
		req := pduDropTestRequest()
		tc.change(&req)
		entry, reason := buildDropEntry(&req)
		require.Nil(t, entry, tc.name)
		require.NotEmpty(t, reason, tc.name)
	}
}

// #WNC PDU-DROP/API
func callCreatePduDrop(p *Processor, req PduDropRequest) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	p.HandleCreatePduDrop(c, req)
	return w
}

// #WNC PDU-DROP/API
func TestPduDropHandlersLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := &Processor{}

	w := callCreatePduDrop(p, pduDropTestRequest())
	require.Equal(t, http.StatusCreated, w.Code)
	var rsp PduDropResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rsp))
	require.NotEmpty(t, rsp.DropId)
	require.Equal(t, "/nsmf-oam/v1/pdu-drop/"+rsp.DropId, w.Header().Get("Location"))
	require.Empty(t, rsp.Affected)
	require.Empty(t, rsp.Skipped)
	dropId := rsp.DropId
	defer smf_context.GetDropRegistry().Remove(dropId)

	w = callCreatePduDrop(p, pduDropTestRequest())
	require.Equal(t, http.StatusConflict, w.Code)

	blackhole := pduDropTestRequest()
	blackhole.Mode = smf_context.DropModeBlackhole
	require.Equal(t, http.StatusNotImplemented, callCreatePduDrop(p, blackhole).Code)

	unknown := pduDropTestRequest()
	unknown.Mode = "unplug"
	require.Equal(t, http.StatusBadRequest, callCreatePduDrop(p, unknown).Code)

	w = httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	p.HandleListPduDrop(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"dropId":"`+dropId+`"`)

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	p.HandleDeletePduDrop(c, dropId)
	require.Equal(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	p.HandleDeletePduDrop(c, dropId)
	require.Equal(t, http.StatusNotFound, w.Code)
}

// #WNC PDU-DROP/REJECT
func TestPduDropRejectEntry(t *testing.T) {
	p := &Processor{}
	req := pduDropTestRequest()
	entry, _ := buildDropEntry(&req)
	_, added := smf_context.GetDropRegistry().Add(entry)
	require.True(t, added)
	defer smf_context.GetDropRegistry().Remove(entry.DropId)

	sc := &smf_context.SMContext{}
	sc.SmfPduSessionSmContextCreateData = &models.SmfPduSessionSmContextCreateData{
		Supi: "imsi-001", Dnn: "pdu-drop-unit-test", SNssai: &models.Snssai{Sst: 1, Sd: "000001"},
	}
	require.Same(t, entry, p.pduDropRejectEntry(sc))

	sc.Dnn = "internet"
	require.Nil(t, p.pduDropRejectEntry(sc))
}
