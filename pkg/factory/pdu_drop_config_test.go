package factory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"
)

// #WNC PDU-DROP/CONFIG
// A missing pduDrop block must leave the drop API off.
func TestPduDropConfigDefaultsOff(t *testing.T) {
	c := &Config{Configuration: &Configuration{}}
	require.False(t, c.GetPduDropEnable())
	require.False(t, c.GetPduDropSkipOAuth())

	empty := &Config{}
	require.False(t, empty.GetPduDropEnable())
	require.False(t, empty.GetPduDropSkipOAuth())
}

// #WNC PDU-DROP/CONFIG
func TestPduDropConfigFromYAML(t *testing.T) {
	var cfg Configuration
	err := yaml.Unmarshal([]byte("pduDrop:\n  enable: true\n  skipOAuth: true\n"), &cfg)
	require.NoError(t, err)

	c := &Config{Configuration: &cfg}
	require.True(t, c.GetPduDropEnable())
	require.True(t, c.GetPduDropSkipOAuth())
}
