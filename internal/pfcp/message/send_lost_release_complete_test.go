package message

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/free5gc/pfcp"
	"github.com/free5gc/pfcp/pfcpType"
	"github.com/free5gc/pfcp/pfcpUdp"
)

func deletionResponse(seid uint64, cause *pfcpType.Cause) *pfcpUdp.Message {
	return &pfcpUdp.Message{
		PfcpMessage: &pfcp.Message{
			Header: pfcp.Header{MessageType: pfcp.PFCP_SESSION_DELETION_RESPONSE, SEID: seid},
			Body:   pfcp.PFCPSessionDeletionResponse{Cause: cause},
		},
	}
}

// #WNC LOST-RELEASE-COMPLETE/NOT-FOUND
// Only header SEID 0 together with cause "Session context not found" passes the SEID check.
func TestIsDeletionSessionNotFound(t *testing.T) {
	notFound := &pfcpType.Cause{CauseValue: pfcpType.CauseSessionContextNotFound}
	accepted := &pfcpType.Cause{CauseValue: pfcpType.CauseRequestAccepted}
	cases := []struct {
		name string
		msg  *pfcpUdp.Message
		want bool
	}{
		{"SEID 0 and session context not found", deletionResponse(0, notFound), true},
		{"SEID 0 and request accepted", deletionResponse(0, accepted), false},
		{"SEID 0 and no cause", deletionResponse(0, nil), false},
		{"CP SEID 0x1a and session context not found", deletionResponse(0x1a, notFound), false},
		{"no message", nil, false},
		{"no PFCP message", &pfcpUdp.Message{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, isDeletionSessionNotFound(tc.msg))
		})
	}
}
