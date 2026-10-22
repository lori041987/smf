package sbi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/free5gc/openapi/models"
	smf_context "github.com/free5gc/smf/internal/context"
	"github.com/free5gc/smf/internal/logger"
	"github.com/free5gc/smf/internal/sbi/processor"
	util_oauth "github.com/free5gc/smf/internal/util/oauth"
	"github.com/free5gc/smf/pkg/factory"
)

// #WNC PDU-DROP/API
// getPduDropRoutes returns the routes under /nsmf-oam/v1 that drop and restore PDU sessions.
func (s *Server) getPduDropRoutes() []Route {
	return []Route{
		{
			Name:    "Create PDU Drop",
			Method:  http.MethodPost,
			Pattern: "/pdu-drop",
			APIFunc: s.HTTPCreatePduDrop,
		},
		{
			Name:    "List PDU Drops",
			Method:  http.MethodGet,
			Pattern: "/pdu-drop",
			APIFunc: s.HTTPListPduDrop,
		},
		{
			Name:    "Delete PDU Drop",
			Method:  http.MethodDelete,
			Pattern: "/pdu-drop/:dropId",
			APIFunc: s.HTTPDeletePduDrop,
		},
	}
}

// #WNC PDU-DROP/API
func (s *Server) HTTPCreatePduDrop(c *gin.Context) {
	var req processor.PduDropRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.SBILog.Warnf("#WNC PDU-DROP/API cannot parse request body: %v", err)
		c.JSON(http.StatusBadRequest, models.ProblemDetails{
			Title:  http.StatusText(http.StatusBadRequest),
			Status: http.StatusBadRequest,
			Detail: err.Error(),
		})
		return
	}
	s.Processor().HandleCreatePduDrop(c, req)
}

// #WNC PDU-DROP/API
func (s *Server) HTTPListPduDrop(c *gin.Context) {
	s.Processor().HandleListPduDrop(c)
}

// #WNC PDU-DROP/RESTORE
func (s *Server) HTTPDeletePduDrop(c *gin.Context) {
	s.Processor().HandleDeletePduDrop(c, c.Params.ByName("dropId"))
}

// #WNC PDU-DROP/CONFIG
// registerPduDropRoutes adds the drop routes only when pduDrop.enable is true.
// With pduDrop.skipOAuth true, the routes skip the NRF token check that the other OAM routes use.
func registerPduDropRoutes(router *gin.Engine, cfg *factory.Config, routes []Route) {
	if !cfg.GetPduDropEnable() {
		logger.InitLog.Debugf("#WNC PDU-DROP/CONFIG pduDrop.enable is false, drop routes not registered")
		return
	}
	group := router.Group(factory.SmfOamUriPrefix)
	if cfg.GetPduDropSkipOAuth() {
		logger.InitLog.Warnf("#WNC PDU-DROP/CONFIG drop routes registered under %s without OAuth2 check",
			factory.SmfOamUriPrefix)
	} else {
		routerAuthorizationCheck := util_oauth.NewRouterAuthorizationCheck(models.ServiceName_NSMF_OAM)
		group.Use(func(c *gin.Context) {
			routerAuthorizationCheck.Check(c, smf_context.GetSelf())
		})
		logger.InitLog.Infof("#WNC PDU-DROP/CONFIG drop routes registered under %s with OAuth2 check",
			factory.SmfOamUriPrefix)
	}
	applyRoutes(group, routes)
}
