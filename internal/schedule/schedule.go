package schedule

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"

	"github.com/appbip/appbip/internal/people"

	_ "time/tzdata"
)

const retryDelay = 10 * time.Second

// IncludeSaturday: true = chấm công cả thứ 7 (cùng khung giờ như ngày thường);
// false = chỉ thứ 2–thứ 6. Chủ nhật luôn nghỉ.
var IncludeSaturday = true

// Holidays: các ngày nghỉ (YYYY-MM-DD, giờ VN) — schedule không chấm công ngày này,
// kể cả khi rơi vào thứ 2–thứ 7. Thêm/bớt ngày ở đây rồi build lại.
var Holidays = []string{
	"2026-11-24",
}

// Lần check-in đầu mỗi ngày nằm trong khoảng này, tính cả hai mốc.
const (
	firstCheckInH = 7
	firstCheckInM = 38
	firstCheckInS = 0
	lastCheckInH  = 7
	lastCheckInM  = 45
	lastCheckInS  = 0
)

// actionWindow là khung retry liên tục. Hết giờ hoặc đã thành công thì dừng.
type actionWindow struct {
	Action string
	Label  string
	StartH int
	StartM int
	StartS int
	EndH   int
	EndM   int
	EndS   int
}

func dayWindows() []actionWindow {
	return []actionWindow{
		{Action: "check-in", Label: "check-in", StartH: 7, StartM: 38, StartS: 0, EndH: 8, EndM: 25, EndS: 0},
		{Action: "check-out", Label: "check-out", StartH: 17, StartM: 0, StartS: 0, EndH: 17, EndM: 40, EndS: 0},
	}
}

type Runner interface {
	CheckIn() error
	CheckOut() error
}

func Run(runner Runner) error {
	loc, err := time.LoadLocation(timezone())
	if err != nil {
		return fmt.Errorf("load timezone: %w", err)
	}

	fmt.Printf("appbip schedule (%s, %s) — check-in lần 1 random 07:38:00–07:45:00 rồi retry đến 08:25, check-out 17:00–17:40, retry mỗi %s đến khi OK hoặc hết giờ — Ctrl+C to stop\n", workdaysLabel(), loc.String(), retryDelay)

	var (
		planDate     time.Time
		firstCheckIn time.Time
		succeeded    = map[string]bool{}
		attempt      = map[string]int{}
	)

	for {
		now := time.Now().In(loc)
		today := dateOnly(now)
		if !planDate.Equal(today) {
			planDate = today
			succeeded = map[string]bool{}
			attempt = map[string]int{}
			firstCheckIn = rollFirstCheckIn(now)
			printPlan(now, firstCheckIn)
		}

		if !isWorkDate(now) {
			wake := nextWeekday(now)
			fmt.Printf("off day — sleeping until %s\n", wake.Format("2006-01-02 15:04:05"))
			if err := sleepUntil(wake); err != nil {
				return err
			}
			continue
		}

		win := activeWindow(now, succeeded)
		if win == nil {
			wake := nextWeekday(now)
			fmt.Printf("no remaining windows today — sleeping until %s\n", wake.Format("2006-01-02 15:04:05"))
			if err := sleepUntil(wake); err != nil {
				return err
			}
			continue
		}

		start, end := windowBounds(now, *win)
		if win.Action == "check-in" && attempt[win.Action] == 0 && now.Before(firstCheckIn) {
			fmt.Printf("next: check-in lần 1 at %s (retry đến %s)\n", firstCheckIn.Format("15:04:05"), end.Format("15:04:05"))
			if err := sleepUntil(firstCheckIn); err != nil {
				return err
			}
			continue
		}
		if now.Before(start) {
			fmt.Printf("next: %s at %s (retry đến %s)\n", win.Label, start.Format("15:04:05"), end.Format("15:04:05"))
			if err := sleepUntil(start); err != nil {
				return err
			}
			continue
		}

		attempt[win.Action]++
		n := attempt[win.Action]
		label := fmt.Sprintf("%s lần %d", win.Label, n)
		if runAttempt(runner, label, win.Action) {
			succeeded[win.Action] = true
			fmt.Printf("%s thành công — không retry nữa\n", win.Label)
			continue
		}

		now = time.Now().In(loc)
		_, end = windowBounds(now, *win)
		next := now.Add(retryDelay)
		if !next.Before(end) {
			fmt.Printf("%s hết khung %s — dừng retry\n", win.Label, end.Format("15:04:05"))
			succeeded[win.Action] = true // đóng cửa sổ, không thử thêm trong ngày
			continue
		}
		fmt.Printf("%s fail — cleanup xong, retry sau %s\n", label, retryDelay)
		if err := sleepUntil(next); err != nil {
			return err
		}
	}
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func windowBounds(day time.Time, w actionWindow) (time.Time, time.Time) {
	loc := day.Location()
	start := time.Date(day.Year(), day.Month(), day.Day(), w.StartH, w.StartM, w.StartS, 0, loc)
	end := time.Date(day.Year(), day.Month(), day.Day(), w.EndH, w.EndM, w.EndS, 0, loc)
	return start, end
}

// activeWindow trả cửa sổ đầu tiên chưa thành công và chưa qua giờ kết thúc.
func activeWindow(now time.Time, succeeded map[string]bool) *actionWindow {
	for _, w := range dayWindows() {
		if succeeded[w.Action] {
			continue
		}
		_, end := windowBounds(now, w)
		if !now.Before(end) {
			continue
		}
		cp := w
		return &cp
	}
	return nil
}

func isWorkday(d time.Weekday) bool {
	if d == time.Saturday {
		return IncludeSaturday
	}
	return d >= time.Monday && d <= time.Friday
}

func isHoliday(t time.Time) bool {
	day := t.Format("2006-01-02")
	for _, h := range Holidays {
		if h == day {
			return true
		}
	}
	return false
}

// isWorkDate: đúng thứ cần chấm và không nằm trong Holidays.
func isWorkDate(t time.Time) bool {
	return isWorkday(t.Weekday()) && !isHoliday(t)
}

func workdaysLabel() string {
	if IncludeSaturday {
		return "Mon–Sat"
	}
	return "Mon–Fri"
}

func printPlan(now, firstCheckIn time.Time) {
	if !isWorkDate(now) {
		reason := "off day"
		if isHoliday(now) {
			reason = "holiday"
		}
		fmt.Printf("=== %s (%s) %s — no jobs ===\n", now.Format("2006-01-02"), now.Weekday(), reason)
		return
	}
	fmt.Printf("=== %s (%s) ===\n", now.Format("2006-01-02"), now.Weekday())
	for _, w := range dayWindows() {
		_, end := windowBounds(now, w)
		if w.Action == "check-in" {
			fmt.Printf("  %-12s lần 1 %s  rồi retry mỗi %s đến %s\n", w.Label, firstCheckIn.Format("15:04:05"), retryDelay, end.Format("15:04:05"))
			continue
		}
		start, _ := windowBounds(now, w)
		fmt.Printf("  %-12s %s → %s  retry mỗi %s đến khi OK\n", w.Label, start.Format("15:04:05"), end.Format("15:04:05"), retryDelay)
	}
}

// rollFirstCheckIn picks one second in [07:38:00, 07:45:00] on the same calendar day.
func rollFirstCheckIn(day time.Time) time.Time {
	loc := day.Location()
	start := time.Date(day.Year(), day.Month(), day.Day(), firstCheckInH, firstCheckInM, firstCheckInS, 0, loc)
	end := time.Date(day.Year(), day.Month(), day.Day(), lastCheckInH, lastCheckInM, lastCheckInS, 0, loc)
	span := int(end.Sub(start)/time.Second) + 1
	return start.Add(time.Duration(rand.IntN(span)) * time.Second)
}

func nextWeekday(now time.Time) time.Time {
	d := now.AddDate(0, 0, 1)
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, now.Location())
	for !isWorkDate(d) {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func sleepUntil(t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	<-timer.C
	return nil
}

func runAttempt(runner Runner, label, action string) bool {
	now := time.Now().Format("2006-01-02 15:04:05")
	fmt.Printf("\n=== [%s] %s ===\n", now, label)
	var err error
	switch action {
	case "check-in":
		err = runner.CheckIn()
	case "check-out":
		err = runner.CheckOut()
	default:
		err = fmt.Errorf("unknown action %q", action)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s] fail (đã về Home + xóa đa nhiệm)\n", label)
		logFailure(label, action, err)
		return false
	}
	fmt.Printf("=== [%s] completed ===\n", label)
	return true
}

func logFailure(label, action string, err error) {
	_ = os.MkdirAll("logs", 0o755)
	path := filepath.Join("logs", time.Now().Format("2006-01-02")+".log")
	f, openErr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if openErr != nil {
		fmt.Fprintf(os.Stderr, "log write failed: %v\n", openErr)
		return
	}
	defer f.Close()
	line := fmt.Sprintf("%s\t%s\t%s\t%v\n",
		time.Now().Format("2006-01-02 15:04:05"),
		label,
		action,
		err,
	)
	if _, werr := f.WriteString(line); werr != nil {
		fmt.Fprintf(os.Stderr, "log write failed: %v\n", werr)
	}
	fmt.Printf("logged failure → %s\n", path)
}

func timezone() string {
	if tz := os.Getenv("APPBIP_TZ"); tz != "" {
		return tz
	}
	return "Asia/Ho_Chi_Minh"
}

var _ Runner = (*people.Runner)(nil)
