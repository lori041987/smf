package sbi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	smf_context "github.com/free5gc/smf/internal/context"
	"github.com/free5gc/smf/pkg/factory"
)

// #WNC PDU-DROP/CONFIG
// pduDropProbe registers one stub route through registerPduDropRoutes and returns the status of a GET to it.
func pduDropProbe(t *testing.T, cfg *factory.Config) int {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes := []Route{{
		Name:    "probe",
		Method:  http.MethodGet,
		Pattern: "/pdu-drop",
		APIFunc: func(c *gin.Context) { c.Status(http.StatusOK) },
	}}
	registerPduDropRoutes(router, cfg, routes)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, factory.SmfOamUriPrefix+"/pdu-drop", nil))
	return w.Code
}

// #WNC PDU-DROP/CONFIG
func pduDropConfig(block *factory.PduDropConfig) *factory.Config {
	return &factory.Config{Configuration: &factory.Configuration{PduDrop: block}}
}

// #WNC PDU-DROP/CONFIG
func TestRegisterPduDropRoutes(t *testing.T) {
	smfSelf := smf_context.GetSelf()
	oldRequired := smfSelf.OAuth2Required
	defer func() { smfSelf.OAuth2Required = oldRequired }()
	smfSelf.OAuth2Required = true

	require.Equal(t, http.StatusNotFound, pduDropProbe(t, pduDropConfig(nil)), "missing block")
	require.Equal(t, http.StatusNotFound,
		pduDropProbe(t, pduDropConfig(&factory.PduDropConfig{Enable: false, SkipOAuth: true})), "enable false")
	require.Equal(t, http.StatusOK,
		pduDropProbe(t, pduDropConfig(&factory.PduDropConfig{Enable: true, SkipOAuth: true})), "skipOAuth true")
	require.Equal(t, http.StatusUnauthorized,
		pduDropProbe(t, pduDropConfig(&factory.PduDropConfig{Enable: true, SkipOAuth: false})), "skipOAuth false")
}
