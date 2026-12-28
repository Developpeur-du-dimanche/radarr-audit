package settings

import (
	"context"
	"log/slog"
	"reflect"
	"testing"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/store"
)

func TestSaveAndReopen(t *testing.T) {
	ctx, log := context.Background(), slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	open := func() Values {
		t.Helper()
		m, err := Open(ctx, st, log)
		if err != nil {
			t.Fatal(err)
		}
		return m.Current()
	}
	if !reflect.DeepEqual(open(), Defaults()) {
		t.Error("a new database must use the defaults")
	}
	m, err := Open(ctx, st, log)
	if err != nil {
		t.Fatal(err)
	}
	v := Defaults()
	v.Audit.Severities[audit.PlainH264] = audit.Warning
	v.Audit.OriginalVersionTags = []int{3}
	v.Audit.Bitrates[audit.HEVC][audit.HD] = audit.BitrateRange{Min: 1, Max: 2}
	v.BulkDelaySeconds = 60
	if err := m.Save(ctx, v); err != nil {
		t.Fatal(err)
	}
	if got := open(); !reflect.DeepEqual(got, v) || !reflect.DeepEqual(m.Current(), v) {
		t.Errorf("reopened = %+v", got)
	}

	for name, tt := range map[string]struct {
		raw  string
		want Values
	}{
		"not JSON":                   {"{", Defaults()},
		"out of range":               {`{"bulkDelaySeconds":0}`, Defaults()},
		"saved by an older version":  {`{"bulkDelaySeconds":30}`, Defaults()},
		"severity added afterwards ": {`{"audit":{"severities":{"is_3d":"critical"}}}`, Defaults()},
	} {
		if err := st.SaveSettings(ctx, tt.raw); err != nil {
			t.Fatal(err)
		}
		if got := open(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s = %+v", name, got)
		}
	}
}
