package schedule

import (
	"testing"
	"time"
)

func TestWindowBounds(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 9, 16, 6, 0, 0, 0, loc) // Wednesday
	wins := dayWindows()
	if len(wins) != 2 {
		t.Fatalf("windows = %d", len(wins))
	}
	inStart, inEnd := windowBounds(day, wins[0])
	outStart, outEnd := windowBounds(day, wins[1])
	if inStart.Format("15:04:05") != "07:38:00" || inEnd.Format("15:04:05") != "08:25:00" {
		t.Fatalf("check-in window %s → %s", inStart.Format("15:04:05"), inEnd.Format("15:04:05"))
	}
	if outStart.Format("15:04:05") != "17:00:00" || outEnd.Format("15:04:05") != "17:40:00" {
		t.Fatalf("check-out window %s → %s", outStart.Format("15:04:05"), outEnd.Format("15:04:05"))
	}
}

func TestActiveWindow(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	day := time.Date(2026, 9, 16, 0, 0, 0, 0, loc)

	at := func(h, m, s int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, s, 0, loc)
	}

	w := activeWindow(at(7, 0, 0), nil)
	if w == nil || w.Action != "check-in" {
		t.Fatalf("before window want check-in, got %+v", w)
	}
	w = activeWindow(at(8, 24, 59), nil)
	if w == nil || w.Action != "check-in" {
		t.Fatalf("just before end want check-in, got %+v", w)
	}
	w = activeWindow(at(8, 25, 0), nil)
	if w == nil || w.Action != "check-out" {
		t.Fatalf("at 08:25 want check-out, got %+v", w)
	}
	w = activeWindow(at(8, 10, 0), map[string]bool{"check-in": true})
	if w == nil || w.Action != "check-out" {
		t.Fatalf("after success want check-out, got %+v", w)
	}
	w = activeWindow(at(18, 0, 0), nil)
	if w != nil {
		t.Fatalf("after both windows want nil, got %+v", w)
	}
	w = activeWindow(at(17, 10, 0), map[string]bool{"check-in": true, "check-out": true})
	if w != nil {
		t.Fatalf("both done want nil, got %+v", w)
	}
}

func TestRollFirstCheckIn_WithinRange(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	day := time.Date(2026, 10, 19, 6, 0, 0, 0, loc)
	for i := 0; i < 400; i++ {
		got := rollFirstCheckIn(day)
		if got.Before(time.Date(2026, 10, 19, 7, 38, 0, 0, loc)) || got.After(time.Date(2026, 10, 19, 7, 45, 0, 0, loc)) {
			t.Fatalf("roll %s outside 07:38:00–07:45:00", got.Format("15:04:05"))
		}
		if got.Nanosecond() != 0 || got.Location().String() != loc.String() {
			t.Fatalf("roll %s not whole second in %s", got, loc)
		}
	}
}

func TestIncludeSaturday(t *testing.T) {
	defer func(old bool) { IncludeSaturday = old }(IncludeSaturday)
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	fri := time.Date(2026, 9, 18, 18, 0, 0, 0, loc)
	sat := time.Date(2026, 9, 19, 18, 0, 0, 0, loc)

	IncludeSaturday = true
	if !isWorkday(time.Saturday) || isWorkday(time.Sunday) || !isWorkday(time.Friday) {
		t.Fatalf("IncludeSaturday=true: want Sat on, Sun off, Fri on")
	}
	if got, want := nextWeekday(fri), time.Date(2026, 9, 19, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("nextWeekday(Fri) = %s, want Sat %s", got, want)
	}
	if got, want := nextWeekday(sat), time.Date(2026, 9, 21, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("nextWeekday(Sat) = %s, want Mon %s", got, want)
	}

	IncludeSaturday = false
	if isWorkday(time.Saturday) || isWorkday(time.Sunday) || !isWorkday(time.Friday) {
		t.Fatalf("IncludeSaturday=false: want Sat off, Sun off, Fri on")
	}
	if got, want := nextWeekday(fri), time.Date(2026, 9, 21, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("nextWeekday(Fri) = %s, want Mon %s", got, want)
	}
}

func TestHolidays(t *testing.T) {
	defer func(old []string) { Holidays = old }(Holidays)
	Holidays = []string{"2026-11-24"}
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")

	tue := time.Date(2026, 11, 24, 7, 40, 0, 0, loc)
	if isWorkDate(tue) {
		t.Fatalf("2026-11-24 is a holiday, want not a work date")
	}
	if !isWorkDate(time.Date(2026, 11, 23, 7, 40, 0, 0, loc)) {
		t.Fatalf("2026-11-23 (Mon) want work date")
	}
	mon := time.Date(2026, 11, 23, 18, 0, 0, 0, loc)
	if got, want := nextWeekday(mon), time.Date(2026, 11, 25, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("nextWeekday(Mon 23/11) = %s, want Wed %s", got, want)
	}
}

func TestNextWeekday_SkipsSatSun(t *testing.T) {
	defer func(old bool) { IncludeSaturday = old }(IncludeSaturday)
	defer func(old []string) { Holidays = old }(Holidays)
	IncludeSaturday = false
	Holidays = nil
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	mon := time.Date(2026, 9, 14, 18, 0, 0, 0, loc)
	got := nextWeekday(mon)
	wantTue := time.Date(2026, 9, 15, 0, 0, 0, 0, loc)
	if !got.Equal(wantTue) {
		t.Fatalf("nextWeekday(Mon) = %s, want %s", got, wantTue)
	}
	fri := time.Date(2026, 9, 18, 18, 0, 0, 0, loc)
	got = nextWeekday(fri)
	wantMon := time.Date(2026, 9, 21, 0, 0, 0, 0, loc)
	if !got.Equal(wantMon) {
		t.Fatalf("nextWeekday(Fri) = %s, want %s", got, wantMon)
	}
}
