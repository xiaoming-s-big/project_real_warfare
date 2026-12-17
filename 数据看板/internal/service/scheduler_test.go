package service

import (
	"reflect"
	"testing"
	"time"

	"drama-dashboard/internal/integration/huangya"
)

func TestPendingDates(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	end := start.AddDate(0, 0, 9)
	all := make(map[string]bool)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		all[day.Format("2006-01-02")] = true
	}
	t.Run("interior gap is not hidden by later success", func(t *testing.T) {
		delete(all, "2026-12-03")
		got := pendingDates(start, end, all, false)
		if !reflect.DeepEqual(got, []string{"2026-12-03"}) {
			t.Fatalf("unexpected dates: %v", got)
		}
		all["2026-12-03"] = true
	})
	t.Run("recent seven days refreshed", func(t *testing.T) {
		got := pendingDates(start, end, all, true)
		if len(got) != 7 || got[0] != "2026-12-04" || got[6] != "2026-12-10" {
			t.Fatalf("unexpected dates: %v", got)
		}
	})
	t.Run("several offline days", func(t *testing.T) {
		got := pendingDates(start, start.AddDate(0, 0, 3), map[string]bool{"2026-12-01": true}, false)
		want := []string{"2026-12-02", "2026-12-03", "2026-12-04"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	})
	t.Run("successful empty day is not a gap", func(t *testing.T) {
		if got := pendingDates(start, end, all, false); len(got) != 0 {
			t.Fatalf("unexpected dates: %v", got)
		}
	})
	t.Run("calendar crosses month and year", func(t *testing.T) {
		day := time.Date(2025, 12, 31, 0, 0, 0, 0, time.Local)
		got := pendingDates(day, day.AddDate(0, 0, 1), nil, false)
		if !reflect.DeepEqual(got, []string{"2025-12-31", "2026-01-01"}) {
			t.Fatal(got)
		}
	})
}

func TestValidateSyncDate(t *testing.T) {
	for _, value := range []string{"", "2026-02-30", "not-a-date", time.Now().AddDate(0, 0, 1).Format("2006-01-02")} {
		if _, err := validateSyncDate(value); err == nil {
			t.Errorf("accepted invalid date %q", value)
		}
	}
	if _, err := validateSyncDate(yesterday().Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
}

func TestValidateItems(t *testing.T) {
	valid := huangya.StatItem{DramaID: "123", Platform: "101", StatDate: "2026-12-01"}
	if err := validateItems([]huangya.StatItem{valid}, valid.StatDate); err != nil {
		t.Fatal(err)
	}
	if err := validateItems(nil, valid.StatDate); err != nil {
		t.Fatal(err)
	}
	for _, item := range []huangya.StatItem{
		{Platform: "101", StatDate: valid.StatDate},
		{DramaID: "123", StatDate: valid.StatDate},
		{DramaID: "123", Platform: "101", StatDate: "2026-12-02"},
	} {
		if err := validateItems([]huangya.StatItem{item}, valid.StatDate); err == nil {
			t.Fatalf("accepted invalid item: %+v", item)
		}
	}
}
