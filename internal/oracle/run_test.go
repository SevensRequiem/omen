package oracle

import (
	"net/url"
	"strings"
	"testing"
)

func TestRunRejectsBadValues(t *testing.T) {
	cases := []struct {
		name string
		kv   []string
	}{
		{"repeated", []string{"spread", "one", "spread", "three"}},
		{"control character", []string{"spread", "one\x1b[31m"}},
		{"newline", []string{"spread", "one\ntwo"}},
		{"invalid utf-8", []string{"spread", "\xff\xfe"}},
		{"too long", []string{"spread", strings.Repeat("a", maxValueBytes+1)}},
	}
	for _, c := range cases {
		if _, err := cast(t, "tarot", c.kv...); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
	if _, err := cast(t, "tarot", "spread", strings.Repeat("a", maxValueBytes)); err == nil || strings.Contains(err.Error(), "control") {
		t.Errorf("512 bytes should reach Cast and fail its own check: %v", err)
	}
	if _, err := cast(t, "tarot", "spread", "three"); err != nil {
		t.Error(err)
	}
}

func TestFindAlias(t *testing.T) {
	for _, o := range All() {
		for _, a := range o.Aliases {
			if got, ok := Find(a); !ok || got.Name != o.Name {
				t.Errorf("alias %q of %s resolves to %q, %v", a, o.Name, got.Name, ok)
			}
		}
	}
}

func TestLongMentionsHistoryOnlyIfRecorded(t *testing.T) {
	for _, o := range All() {
		if !o.Record && strings.Contains(strings.ToLower(o.Long), "history") {
			t.Errorf("%s: Long mentions the history but Record is false", o.Name)
		}
	}
}

func TestEpochUnitAlwaysChecked(t *testing.T) {
	for _, time := range []string{"", "2023-11-14", "1700000000"} {
		v := url.Values{"unit": {"bogus"}}
		if time != "" {
			v.Set("time", time)
		}
		o, _ := Find("epoch")
		if _, err := o.Run(v); err == nil {
			t.Errorf("time %q: bad unit accepted", time)
		}
	}
}

func TestGeomancyTextOrder(t *testing.T) {
	r, err := cast(t, "geomancy")
	if err != nil {
		t.Fatal(err)
	}
	text := r.Result.Text()
	for _, want := range []string{"Witnesses (left, right)", "Reconciler"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
}
