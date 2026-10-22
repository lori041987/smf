package context

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/free5gc/openapi/models"
)

// #WNC PDU-DROP/REGISTRY
func TestDropSelectorMatches(t *testing.T) {
	sel := DropSelector{Dnn: "internet", Snssai: models.Snssai{Sst: 1, Sd: "000001"}}
	withSupi := sel
	withSupi.Supi = "imsi-001"
	noSd := DropSelector{Dnn: "internet", Snssai: models.Snssai{Sst: 1}}
	upperSd := DropSelector{Dnn: "internet", Snssai: models.Snssai{Sst: 1, Sd: "0007D0"}}

	cases := []struct {
		name  string
		sel   DropSelector
		supi  string
		dnn   string
		nssai *models.Snssai
		want  bool
	}{
		{"same slice, any UE", sel, "imsi-002", "internet", &models.Snssai{Sst: 1, Sd: "000001"}, true},
		{"SD compare ignores case", upperSd, "imsi-002", "internet", &models.Snssai{Sst: 1, Sd: "0007d0"}, true},
		{"other SD", sel, "imsi-002", "internet", &models.Snssai{Sst: 1, Sd: "000002"}, false},
		{"other DNN", sel, "imsi-002", "ims", &models.Snssai{Sst: 1, Sd: "000001"}, false},
		{"other SST", sel, "imsi-002", "internet", &models.Snssai{Sst: 2, Sd: "000001"}, false},
		{"nil S-NSSAI", sel, "imsi-002", "internet", nil, false},
		{"SUPI given and equal", withSupi, "imsi-001", "internet", &models.Snssai{Sst: 1, Sd: "000001"}, true},
		{"SUPI given and different", withSupi, "imsi-002", "internet", &models.Snssai{Sst: 1, Sd: "000001"}, false},
		{"no SD matches no SD", noSd, "imsi-002", "internet", &models.Snssai{Sst: 1}, true},
		{"no SD does not match an SD", noSd, "imsi-002", "internet", &models.Snssai{Sst: 1, Sd: "000001"}, false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, tc.sel.Matches(tc.supi, tc.dnn, tc.nssai), tc.name)
	}
}

// #WNC PDU-DROP/REGISTRY
func TestDropRegistryAddConflictMatchRemove(t *testing.T) {
	r := NewDropRegistry()
	sel := DropSelector{Dnn: "internet", Snssai: models.Snssai{Sst: 1, Sd: "000001"}}

	older := &DropEntry{Mode: DropModeGraceful, Selector: sel, RejectCause: 26}
	conflictId, added := r.Add(older)
	require.True(t, added)
	require.Empty(t, conflictId)
	require.Equal(t, "1", older.DropId)
	require.False(t, older.CreatedAt.IsZero())

	duplicate := &DropEntry{Mode: DropModeGraceful, Selector: sel}
	conflictId, added = r.Add(duplicate)
	require.False(t, added)
	require.Equal(t, "1", conflictId)

	narrower := &DropEntry{Mode: DropModeGraceful, Selector: DropSelector{
		Dnn: "internet", Snssai: models.Snssai{Sst: 1, Sd: "000001"}, Supi: "imsi-001",
	}, RejectCause: 27}
	_, added = r.Add(narrower)
	require.True(t, added)
	require.Equal(t, "2", narrower.DropId)

	nssai := &models.Snssai{Sst: 1, Sd: "000001"}
	require.Same(t, older, r.Match("imsi-001", "internet", nssai, nil), "the oldest matching entry wins")
	require.Same(t, narrower, r.Match("imsi-001", "internet", nssai,
		func(e *DropEntry) bool { return e.RejectCause == 27 }), "the filter skips the older entry")
	require.Nil(t, r.Match("imsi-001", "ims", nssai, nil))

	require.Len(t, r.List(), 2)
	require.Same(t, narrower, r.Get("2"))
	require.Nil(t, r.Get("9"))

	require.True(t, r.Remove("1"))
	require.False(t, r.Remove("1"))
	require.Same(t, narrower, r.Match("imsi-001", "internet", nssai, nil))
	require.NotNil(t, r.List())
}

// #WNC PDU-DROP/REGISTRY
func TestSMContextsMatching(t *testing.T) {
	hit := &SMContext{Ref: "pdu-drop-test-hit", SmfPduSessionSmContextCreateData: &models.SmfPduSessionSmContextCreateData{
		Supi: "imsi-001", Dnn: "pdu-drop-test", SNssai: &models.Snssai{Sst: 1, Sd: "000001"},
	}}
	miss := &SMContext{Ref: "pdu-drop-test-miss", SmfPduSessionSmContextCreateData: &models.SmfPduSessionSmContextCreateData{
		Supi: "imsi-001", Dnn: "pdu-drop-test", SNssai: &models.Snssai{Sst: 1, Sd: "000002"},
	}}
	noData := &SMContext{Ref: "pdu-drop-test-nodata"}
	for _, sc := range []*SMContext{hit, miss, noData} {
		smContextPool.Store(sc.Ref, sc)
		defer smContextPool.Delete(sc.Ref)
	}

	got := SMContextsMatching(DropSelector{Dnn: "pdu-drop-test", Snssai: models.Snssai{Sst: 1, Sd: "000001"}})
	require.Equal(t, []*SMContext{hit}, got)
}
