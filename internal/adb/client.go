package adb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Mọi lệnh adb đều có hạn — tránh treo cả schedule khi cáp USB rớt giữa lệnh.
const commandTimeout = 60 * time.Second

type Client struct {
	binary string
	device string
}

func New(binary, device string) *Client {
	if binary == "" {
		binary = "adb"
	}
	return &Client{binary: binary, device: device}
}

// ScreenSize returns the current pixel size from `wm size`.
// Override size wins when present; otherwise Physical size.
func (c *Client) ScreenSize() (int, int, error) {
	out, err := c.deviceCmd("shell", "wm", "size")
	if err != nil {
		return 0, 0, err
	}
	var physical, override string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Physical size:"):
			physical = strings.TrimSpace(strings.TrimPrefix(line, "Physical size:"))
		case strings.HasPrefix(line, "Override size:"):
			override = strings.TrimSpace(strings.TrimPrefix(line, "Override size:"))
		}
	}
	raw := override
	if raw == "" {
		raw = physical
	}
	parts := strings.Split(raw, "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("wm size: %q", out)
	}
	w, err1 := strconv.Atoi(parts[0])
	h, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("wm size: %q", out)
	}
	return w, h, nil
}

func (c *Client) FirstDevice() (string, error) {
	out, err := c.run("devices")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Fields(strings.TrimSpace(line))
		if len(parts) >= 2 && parts[1] == "device" {
			return parts[0], nil
		}
	}
	return "", fmt.Errorf("no adb device found")
}

func (c *Client) Swipe(x1, y1, x2, y2, durationMs int) error {
	if durationMs <= 0 {
		durationMs = 400
	}
	_, err := c.deviceCmd("shell", "input", "swipe",
		itoa(x1), itoa(y1), itoa(x2), itoa(y2), itoa(durationMs))
	return err
}

func (c *Client) KeyEvent(code int) error {
	_, err := c.deviceCmd("shell", "input", "keyevent", itoa(code))
	return err
}

func (c *Client) Home() error {
	return c.KeyEvent(3) // KEYCODE_HOME
}

const screenOnDelay = 1200 * time.Millisecond

// Wake turns the screen on. KEYCODE_WAKEUP does not toggle an already-on screen
// the way KEYCODE_POWER does, so a lit phone stays lit.
func (c *Client) Wake() error {
	_ = c.KeyEvent(224) // KEYCODE_WAKEUP
	c.Sleep(screenOnDelay)
	return nil
}

// ScreenOff puts the tablet to sleep (turns screen off).
func (c *Client) ScreenOff() error {
	return c.KeyEvent(26) // KEYCODE_POWER
}

// SwipeUpUnlock swipes on the lock screen to wake into the launcher.
func (c *Client) SwipeUpUnlock(screenWidth, screenHeight int) error {
	midX := screenWidth / 2
	fromY := screenHeight - 50
	toY := screenHeight / 5
	if err := c.Swipe(midX, fromY, midX, toY, 800); err != nil {
		return err
	}
	c.Sleep(400 * time.Millisecond)
	_, _ = c.deviceCmd("shell", "wm", "dismiss-keyguard")
	return nil
}

// SwipeUpHome swipes on the launcher to the page with app icons.
func (c *Client) SwipeUpHome(screenWidth, screenHeight int) error {
	midX := screenWidth / 2
	fromY := screenHeight * 17 / 20 // ~1795 on 2112px
	toY := screenHeight * 3 / 10    // ~633
	return c.Swipe(midX, fromY, midX, toY, 500)
}

func (c *Client) Tap(x, y int) error {
	_, err := c.deviceCmd("shell", "input", "tap", itoa(x), itoa(y))
	return err
}

// Text gõ chuỗi vào ô đang focus. Bọc nháy đơn để shell trên máy không hiểu sai @ $ & ; ...
func (c *Client) Text(text string) error {
	escaped := strings.ReplaceAll(text, " ", "%s")
	quoted := "'" + strings.ReplaceAll(escaped, "'", `'\''`) + "'"
	_, err := c.deviceCmd("shell", "input", "text", quoted)
	return err
}

// KeyEvents gửi nhiều phím trong một lệnh adb.
func (c *Client) KeyEvents(codes ...int) error {
	if len(codes) == 0 {
		return nil
	}
	args := []string{"shell", "input", "keyevent"}
	for _, code := range codes {
		args = append(args, itoa(code))
	}
	_, err := c.deviceCmd(args...)
	return err
}

// ClearFocusedField: con trỏ về cuối ô rồi xóa n ký tự.
func (c *Client) ClearFocusedField(n int) error {
	if err := c.KeyEvent(123); err != nil { // KEYCODE_MOVE_END
		return err
	}
	codes := make([]int, n)
	for i := range codes {
		codes[i] = 67 // KEYCODE_DEL
	}
	return c.KeyEvents(codes...)
}

// KeyboardShown đọc mInputShown từ dumpsys input_method.
func (c *Client) KeyboardShown() (bool, error) {
	out, err := c.deviceCmd("shell", "dumpsys", "input_method")
	if err != nil {
		return false, err
	}
	return strings.Contains(out, "mInputShown=true"), nil
}

// HideKeyboard bấm BACK chỉ khi bàn phím đang hiện — BACK lúc không có bàn phím sẽ thoát màn hình.
func (c *Client) HideKeyboard() error {
	shown, err := c.KeyboardShown()
	if err != nil || !shown {
		return err
	}
	if err := c.KeyEvent(4); err != nil { // KEYCODE_BACK
		return err
	}
	c.Sleep(800 * time.Millisecond)
	if shown, err := c.KeyboardShown(); err == nil && shown {
		return fmt.Errorf("keyboard still shown after BACK")
	}
	return nil
}

func (c *Client) Launch(pkg, activity string) error {
	_, err := c.deviceCmd("shell", "am", "start", "-n", pkg+"/"+activity)
	return err
}

// Navigation / recents coords for Samsung SM-P619 (1200×2000).
// Old SM-X406B (1320×2112) values scaled + KEYCODE_APP_SWITCH as primary open.
const (
	RecentsButtonX = 872
	RecentsButtonY = 1966
	// Swipe up to dismiss the foreground card in Recents.
	RecentsCardSwipeFromX = 600
	RecentsCardSwipeFromY = 1100
	RecentsCardSwipeToY   = 200
)

// OpenRecents opens the ||| Recents / overview screen.
// Prefer KEYCODE_APP_SWITCH (187); fall back to tapping the nav ||| button.
func (c *Client) OpenRecents() error {
	if err := c.KeyEvent(187); err != nil { // KEYCODE_APP_SWITCH
		return err
	}
	c.Sleep(800 * time.Millisecond)
	return nil
}

// OpenRecentsByNavTap taps the on-screen ||| button (3-button navigation).
func (c *Client) OpenRecentsByNavTap() error {
	return c.Tap(RecentsButtonX, RecentsButtonY)
}

func (c *Client) ForceStop(pkg string) error {
	_, err := c.deviceCmd("shell", "am", "force-stop", pkg)
	return err
}

func (c *Client) Sleep(d time.Duration) {
	time.Sleep(d)
}

// ScreenshotPNG captures the current screen as PNG bytes (adb exec-out screencap -p).
func (c *Client) ScreenshotPNG() ([]byte, error) {
	args := []string{"exec-out", "screencap", "-p"}
	all := args
	if c.device != "" {
		all = append([]string{"-s", c.device}, args...)
	}
	data, err := c.execBytes(args, all)
	if err != nil {
		return nil, err
	}
	if len(data) < 8 || data[0] != 0x89 || data[1] != 'P' || data[2] != 'N' || data[3] != 'G' {
		return nil, fmt.Errorf("adb screencap: response is not a PNG (%d bytes)", len(data))
	}
	return data, nil
}

func (c *Client) deviceCmd(args ...string) (string, error) {
	all := args
	if c.device != "" {
		all = append([]string{"-s", c.device}, args...)
	}
	return c.exec(args, all)
}

func (c *Client) run(args ...string) (string, error) {
	return c.exec(args, args)
}

// exec runs adb with a timeout; label is what shows up in error messages.
func (c *Client) exec(label, args []string) (string, error) {
	data, err := c.execBytes(label, args)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// execBytes runs adb and returns raw stdout (needed for PNG screencap).
func (c *Client) execBytes(label, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("adb %s: timeout sau %s", strings.Join(label, " "), commandTimeout)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return nil, fmt.Errorf("adb %s: %w: %s", strings.Join(label, " "), err, msg)
	}
	return stdout.Bytes(), nil
}

func itoa(v int) string {
	return fmt.Sprintf("%d", v)
}
