package context

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/free5gc/nas"
	"github.com/free5gc/nas/nasMessage"
)

// #WNC PDU-DROP/BACKOFF
func TestEncodeGPRSTimer3RoundsUp(t *testing.T) {
	cases := []struct{ in, want uint32 }{
		{0, 0}, {2, 2}, {3, 4}, {62, 62}, {63, 90}, {1800, 1800}, {3600, 3600},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, EncodeGPRSTimer3(tc.in).Seconds(), "input %d", tc.in)
	}
	require.Nil(t, EncodeGPRSTimer3(0))
	require.Equal(t, &GPRSTimer3{Unit: 3, Value: 2}, EncodeGPRSTimer3(3))
	require.Equal(t, &GPRSTimer3{Unit: 4, Value: 3}, EncodeGPRSTimer3(63))
}

// #WNC PDU-DROP/BACKOFF
func TestRejectCarriesBackoff(t *testing.T) {
	sc := &SMContext{PDUSessionID: 5, Pti: 7}
	buf, err := BuildGSMPDUSessionEstablishmentRejectWithBackoff(
		sc, nasMessage.Cause5GSMInsufficientResources, EncodeGPRSTimer3(60))
	require.NoError(t, err)

	m := nas.NewMessage()
	require.NoError(t, m.PlainNasDecode(&buf))
	rej := m.GsmMessage.PDUSessionEstablishmentReject
	require.Equal(t, nasMessage.Cause5GSMInsufficientResources, rej.GetCauseValue())
	require.NotNil(t, rej.BackoffTimerValue)
	require.Equal(t, nasMessage.PDUSessionEstablishmentRejectBackoffTimerValueType, rej.BackoffTimerValue.GetIei())
	require.Equal(t, uint8(3), rej.BackoffTimerValue.GetUnitTimerValue())
	require.Equal(t, uint8(30), rej.BackoffTimerValue.GetTimerValue())
}

// #WNC PDU-DROP/BACKOFF
func TestRejectWithoutBackoffHasNoIE(t *testing.T) {
	sc := &SMContext{PDUSessionID: 5, Pti: 7}
	buf, err := BuildGSMPDUSessionEstablishmentReject(sc, nasMessage.Cause5GSMInsufficientResources)
	require.NoError(t, err)

	m := nas.NewMessage()
	require.NoError(t, m.PlainNasDecode(&buf))
	require.Nil(t, m.GsmMessage.PDUSessionEstablishmentReject.BackoffTimerValue)
}

// #WNC PDU-DROP/BACKOFF
func TestReleaseCommandCarriesCauseAndBackoff(t *testing.T) {
	sc := &SMContext{PDUSessionID: 5, Pti: 7}
	buf, err := BuildGSMPDUSessionReleaseCommandWithBackoff(
		sc, nasMessage.Cause5GSMRegularDeactivation, false, EncodeGPRSTimer3(120))
	require.NoError(t, err)

	m := nas.NewMessage()
	require.NoError(t, m.PlainNasDecode(&buf))
	rel := m.GsmMessage.PDUSessionReleaseCommand
	require.Equal(t, nasMessage.Cause5GSMRegularDeactivation, rel.GetCauseValue())
	require.Equal(t, uint8(0), rel.GetPTI())
	require.NotNil(t, rel.BackoffTimerValue)
	// 120 s does not fit the 2 s unit (60 > 31), so the encoder picks the 30 s unit with value 4.
	require.Equal(t, uint8(4), rel.BackoffTimerValue.GetUnitTimerValue())
	require.Equal(t, uint8(4), rel.BackoffTimerValue.GetTimerValue())
}
