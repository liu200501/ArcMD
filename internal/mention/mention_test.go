package mention

import (
	"testing"
	"time"
)

func TestTriggerAllowsChineseProseBeforeAt(t *testing.T) {
	for _, tc := range []struct {
		text  string
		caret int
		at    int
		typed string
		ok    bool
	}{
		{"周报@", 3, 2, "", true},
		{"元数据: 中文@今天", 10, 7, "今天", true},
		{"a@", 2, 0, "", false},
		{"user1@", 6, 0, "", false},
		{"@", 1, 0, "", true},
		{"前@内容", 2, 1, "", true},
	} {
		at, typed, ok := Trigger([]rune(tc.text), tc.caret)
		if ok != tc.ok || at != tc.at || typed != tc.typed {
			t.Errorf("Trigger(%q, %d) = (%d, %q, %v), want (%d, %q, %v)", tc.text, tc.caret, at, typed, ok, tc.at, tc.typed, tc.ok)
		}
	}
}

func TestDateOptionsTodayToSecondOthersDateOnly(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 8, 7, 0, time.FixedZone("CST", 8*3600))
	got := DateOptions(now)
	if len(got) != 3 {
		t.Fatalf("DateOptions returned %d options, want 3", len(got))
	}
	if got[0].Insert != "2026-12-28 09-08-07" {
		t.Errorf("today = %q, want 2026-12-28 09-08-07", got[0].Insert)
	}
	if got[1].Insert != "2026-12-29" {
		t.Errorf("tomorrow = %q, want 2026-12-29", got[1].Insert)
	}
	if got[2].Insert != "2026-12-27" {
		t.Errorf("yesterday = %q, want 2026-12-27", got[2].Insert)
	}
}
