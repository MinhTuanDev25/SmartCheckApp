package adb

import (
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type uiNode struct {
	Text        string   `xml:"text,attr"`
	ContentDesc string   `xml:"content-desc,attr"`
	Bounds      string   `xml:"bounds,attr"`
	Clickable   string   `xml:"clickable,attr"`
	Nodes       []uiNode `xml:"node"`
}

type uiHierarchy struct {
	Nodes []uiNode `xml:"node"`
}

var boundsRe = regexp.MustCompile(`\[(\d+),(\d+)\]\[(\d+),(\d+)\]`)

func (c *Client) DumpUI(retries int) (string, error) {
	if retries <= 0 {
		retries = 5
	}
	var lastErr error
	for i := 0; i < retries; i++ {
		// Xóa file cũ trước: dump lỗi ("null root node") vẫn exit 0 và để lại file lần trước.
		_, _ = c.deviceCmd("shell", "rm", "-f", "/sdcard/appbip_ui.xml")
		// Lỗi ("null root node") in ra stderr, stdout trống — chỉ tin khi stdout báo đã dump.
		res, err := c.deviceCmd("shell", "uiautomator", "dump", "/sdcard/appbip_ui.xml")
		if err == nil && !strings.Contains(res, "dumped to") {
			err = fmt.Errorf("uiautomator dump failed (no root node)")
		}
		if err != nil {
			lastErr = err
			c.Sleep(2 * time.Second)
			continue
		}
		out, err := c.deviceCmd("shell", "cat", "/sdcard/appbip_ui.xml")
		if err != nil {
			lastErr = err
			c.Sleep(2 * time.Second)
			continue
		}
		if strings.Contains(out, "<hierarchy") {
			return out, nil
		}
		lastErr = fmt.Errorf("empty ui dump")
		c.Sleep(2 * time.Second)
	}
	return "", lastErr
}

func (c *Client) HasLabel(label string) (bool, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return false, err
	}
	_, _, found := findLabelCenter(dump, label)
	return found, nil
}

// HasAnyLabel returns true if any exact label is on screen.
func (c *Client) HasAnyLabel(labels ...string) (bool, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return false, err
	}
	for _, label := range labels {
		if _, _, ok := findLabelCenter(dump, label); ok {
			return true, nil
		}
	}
	return false, nil
}

// HasAnyLabelContains returns true if any label substring appears in text/content-desc.
func (c *Client) HasAnyLabelContains(substrs ...string) (bool, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return false, err
	}
	for _, substr := range substrs {
		if _, _, ok := findLabelContainsCenter(dump, substr); ok {
			return true, nil
		}
	}
	return false, nil
}

// WaitAndTapAnyContains polls until any substr matches (foldVN), then taps it.
// Returns tap coords and which needle matched.
func (c *Client) WaitAndTapAnyContains(timeout time.Duration, substrs ...string) (int, int, string, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		dump, err := c.DumpUI(3)
		if err != nil {
			lastErr = err
			c.Sleep(2 * time.Second)
			continue
		}
		for _, substr := range substrs {
			x, y, ok := findLabelContainsCenterPreferClickable(dump, substr)
			if !ok {
				continue
			}
			if err := c.Tap(x, y); err != nil {
				return 0, 0, "", err
			}
			return x, y, substr, nil
		}
		c.Sleep(2 * time.Second)
	}
	if lastErr != nil {
		return 0, 0, "", fmt.Errorf("timeout waiting for labels containing %v: %w", substrs, lastErr)
	}
	return 0, 0, "", fmt.Errorf("timeout waiting for labels containing %v", substrs)
}

// WaitForAnyLabelContains polls until any substring appears or timeout.
func (c *Client) WaitForAnyLabelContains(timeout time.Duration, substrs ...string) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ok, err := c.HasAnyLabelContains(substrs...)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		c.Sleep(2 * time.Second)
	}
	return fmt.Errorf("timeout waiting for labels containing %v", substrs)
}

// WaitUntilLabelGone polls until exact label is no longer on screen.
func (c *Client) WaitUntilLabelGone(label string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ok, err := c.HasLabel(label)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		c.Sleep(2 * time.Second)
	}
	return fmt.Errorf("timeout waiting for %q to disappear", label)
}

// TapByLabelContains taps the best matching element (prefers clickable nodes).
func (c *Client) TapByLabelContains(substr string) (int, int, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return 0, 0, err
	}
	x, y, found := findLabelContainsCenterPreferClickable(dump, substr)
	if !found {
		return 0, 0, fmt.Errorf("label containing %q not found on screen", substr)
	}
	return x, y, c.Tap(x, y)
}

func (c *Client) TapByLabel(label string) (int, int, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return 0, 0, err
	}
	x, y, found := findLabelCenterPreferClickable(dump, label)
	if !found {
		return 0, 0, fmt.Errorf("label %q not found on screen", label)
	}
	return x, y, c.Tap(x, y)
}

// TapByLabelOrCoords tries label tap first, then falls back to fixed coordinates.
func (c *Client) TapByLabelOrCoords(label string, fallbackX, fallbackY int) (int, int, error) {
	x, y, err := c.TapByLabel(label)
	if err == nil {
		return x, y, nil
	}
	if err := c.Tap(fallbackX, fallbackY); err != nil {
		return 0, 0, err
	}
	return fallbackX, fallbackY, nil
}

// TapByLabelContainsOrCoords tries contains-match tap first, then fixed coordinates.
func (c *Client) TapByLabelContainsOrCoords(substr string, fallbackX, fallbackY int) (int, int, error) {
	x, y, err := c.TapByLabelContains(substr)
	if err == nil {
		return x, y, nil
	}
	if err := c.Tap(fallbackX, fallbackY); err != nil {
		return 0, 0, err
	}
	return fallbackX, fallbackY, nil
}

func findConfirmButtonCenter(dump string) (int, int, bool) {
	const minY = 850 // popup button zone on SM-X406B
	var matches []uiMatch
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		text, desc, bounds, clickable := readNodeAttrs(se)
		val := displayValue(text, desc)
		if !isConfirmButtonText(val) {
			continue
		}
		x, y, ok := boundsCenter(bounds)
		if !ok || y < minY {
			continue
		}
		matches = append(matches, uiMatch{
			x: x, y: y, area: boundsArea(bounds),
			clickable: clickable == "true",
			exact:     true,
		})
	}
	return pickBestMatch(matches)
}

func isConfirmButtonText(value string) bool {
	s := strings.TrimSpace(value)
	if s == "" || len([]rune(s)) > 40 {
		return false
	}
	// App dump thường dùng Unicode tổ hợp (XÁC NHẬN) ≠ NFC "XÁC NHẬN".
	folded := foldVN(s)
	return folded == "xac nhan" ||
		folded == "dong y" ||
		folded == "ok" ||
		strings.Contains(folded, "xac nhan")
}

// foldVN lowercases and strips Vietnamese diacritics / combining marks → ASCII letters.
func foldVN(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if mapped, ok := vnFold[r]; ok {
			b.WriteRune(mapped)
			continue
		}
		if r >= 'a' && r <= 'z' || r == ' ' {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Common Vietnamese letters (NFC) → base Latin. Combining marks handled via unicode.Mn.
var vnFold = map[rune]rune{
	'à': 'a', 'á': 'a', 'ả': 'a', 'ã': 'a', 'ạ': 'a',
	'ă': 'a', 'ằ': 'a', 'ắ': 'a', 'ẳ': 'a', 'ẵ': 'a', 'ặ': 'a',
	'â': 'a', 'ầ': 'a', 'ấ': 'a', 'ẩ': 'a', 'ẫ': 'a', 'ậ': 'a',
	'è': 'e', 'é': 'e', 'ẻ': 'e', 'ẽ': 'e', 'ẹ': 'e',
	'ê': 'e', 'ề': 'e', 'ế': 'e', 'ể': 'e', 'ễ': 'e', 'ệ': 'e',
	'ì': 'i', 'í': 'i', 'ỉ': 'i', 'ĩ': 'i', 'ị': 'i',
	'ò': 'o', 'ó': 'o', 'ỏ': 'o', 'õ': 'o', 'ọ': 'o',
	'ô': 'o', 'ồ': 'o', 'ố': 'o', 'ổ': 'o', 'ỗ': 'o', 'ộ': 'o',
	'ơ': 'o', 'ờ': 'o', 'ớ': 'o', 'ở': 'o', 'ỡ': 'o', 'ợ': 'o',
	'ù': 'u', 'ú': 'u', 'ủ': 'u', 'ũ': 'u', 'ụ': 'u',
	'ư': 'u', 'ừ': 'u', 'ứ': 'u', 'ử': 'u', 'ữ': 'u', 'ự': 'u',
	'ỳ': 'y', 'ý': 'y', 'ỷ': 'y', 'ỹ': 'y', 'ỵ': 'y',
	'đ': 'd',
}

// WaitForConfirmPopup waits for a confirm button in the lower dialog area.
func (c *Client) WaitForConfirmPopup(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, _, ok, err := c.findConfirmButton(); err != nil {
			return err
		} else if ok {
			return nil
		}
		c.Sleep(2 * time.Second)
	}
	return fmt.Errorf("confirm popup not detected")
}

// FindConfirmButton locates the confirm button in the popup dialog.
func (c *Client) FindConfirmButton() (int, int, bool, error) {
	return c.findConfirmButton()
}

func (c *Client) findConfirmButton() (int, int, bool, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return 0, 0, false, err
	}
	x, y, ok := findConfirmButtonCenter(dump)
	return x, y, ok, nil
}

func findLabelCenter(dump, label string) (int, int, bool) {
	target := strings.TrimSpace(label)
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		var text, desc, bounds string
		for _, attr := range se.Attr {
			switch attr.Name.Local {
			case "text":
				text = strings.TrimSpace(attr.Value)
			case "content-desc":
				desc = strings.TrimSpace(attr.Value)
			case "bounds":
				bounds = attr.Value
			}
		}
		if text != target && desc != target {
			continue
		}
		x, y, ok := boundsCenter(bounds)
		if !ok {
			continue
		}
		return x, y, true
	}
	return 0, 0, false
}

func findLabelContainsCenter(dump, substr string) (int, int, bool) {
	target := strings.ToLower(strings.TrimSpace(substr))
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		var text, desc, bounds string
		for _, attr := range se.Attr {
			switch attr.Name.Local {
			case "text":
				text = strings.TrimSpace(attr.Value)
			case "content-desc":
				desc = strings.TrimSpace(attr.Value)
			case "bounds":
				bounds = attr.Value
			}
		}
		if !labelContains(text, target) && !labelContains(desc, target) {
			continue
		}
		x, y, ok := boundsCenter(bounds)
		if !ok {
			continue
		}
		return x, y, true
	}
	return 0, 0, false
}

func labelContains(value, target string) bool {
	return strings.Contains(foldVN(value), foldVN(target))
}

type uiMatch struct {
	x, y, area int
	clickable  bool
	exact      bool
}

func findLabelCenterPreferClickable(dump, label string) (int, int, bool) {
	var matches []uiMatch
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		text, desc, bounds, clickable := readNodeAttrs(se)
		val := displayValue(text, desc)
		if foldVN(val) != foldVN(label) {
			continue
		}
		x, y, ok := boundsCenter(bounds)
		if !ok {
			continue
		}
		matches = append(matches, uiMatch{
			x: x, y: y, area: boundsArea(bounds),
			clickable: clickable == "true",
			exact:     foldVN(val) == foldVN(label),
		})
	}
	return pickBestMatch(matches)
}

func findLabelContainsCenterPreferClickable(dump, substr string) (int, int, bool) {
	target := foldVN(substr)
	var matches []uiMatch
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		text, desc, bounds, clickable := readNodeAttrs(se)
		if !labelContains(text, target) && !labelContains(desc, target) {
			continue
		}
		x, y, ok := boundsCenter(bounds)
		if !ok {
			continue
		}
		val := displayValue(text, desc)
		matches = append(matches, uiMatch{
			x: x, y: y, area: boundsArea(bounds),
			clickable: clickable == "true",
			exact:     foldVN(val) == target,
		})
	}
	return pickBestMatch(matches)
}

func readNodeAttrs(se xml.StartElement) (text, desc, bounds, clickable string) {
	for _, attr := range se.Attr {
		switch attr.Name.Local {
		case "text":
			text = strings.TrimSpace(attr.Value)
		case "content-desc":
			desc = strings.TrimSpace(attr.Value)
		case "bounds":
			bounds = attr.Value
		case "clickable":
			clickable = attr.Value
		}
	}
	return text, desc, bounds, clickable
}

func displayValue(text, desc string) string {
	if text != "" {
		return text
	}
	return desc
}

func pickBestMatch(matches []uiMatch) (int, int, bool) {
	if len(matches) == 0 {
		return 0, 0, false
	}
	best := matches[0]
	bestScore := matchScore(best)
	for _, m := range matches[1:] {
		if s := matchScore(m); s > bestScore {
			best = m
			bestScore = s
		}
	}
	return best.x, best.y, true
}

// Prefer clickable + exact label + smaller bounds (button-sized, not full-width container).
func matchScore(m uiMatch) int {
	score := 0
	if m.clickable {
		score += 100
	}
	if m.exact {
		score += 80
	}
	if m.area > 0 && m.area < 500000 {
		score += 20
	}
	score -= m.area / 5000
	return score
}

// Rect là bounds của một node: [X1,Y1][X2,Y2].
type Rect struct {
	X1, Y1, X2, Y2 int
}

func (r Rect) Center() (int, int) {
	return (r.X1 + r.X2) / 2, (r.Y1 + r.Y2) / 2
}

func (r Rect) Area() int {
	return (r.X2 - r.X1) * (r.Y2 - r.Y1)
}

// ContainsCenter: tâm của o nằm trong r.
func (r Rect) ContainsCenter(o Rect) bool {
	x, y := o.Center()
	return x >= r.X1 && x <= r.X2 && y >= r.Y1 && y <= r.Y2
}

// Node là một phần tử UI đã parse từ uiautomator dump (theo thứ tự xuất hiện trong cây).
type Node struct {
	Class      string
	ResourceID string
	Text       string
	Desc       string
	Bounds     Rect
	Clickable  bool
	Password   bool
	Focused    bool
}

// Label: text nếu có, không thì content-desc.
func (n Node) Label() string {
	return displayValue(n.Text, n.Desc)
}

func (n Node) IsEditText() bool {
	return strings.HasSuffix(n.Class, "EditText")
}

// FoldVN: chữ thường, bỏ dấu tiếng Việt — dùng để so label.
func FoldVN(s string) string {
	return foldVN(s)
}

// ParseNodes đọc mọi node có bounds hợp lệ. Text giữ nguyên (không trim) để so giá trị ô nhập.
func ParseNodes(dump string) []Node {
	var nodes []Node
	decoder := xml.NewDecoder(strings.NewReader(dump))
	for {
		tok, err := decoder.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "node" {
			continue
		}
		var n Node
		var bounds string
		for _, attr := range se.Attr {
			switch attr.Name.Local {
			case "class":
				n.Class = attr.Value
			case "resource-id":
				n.ResourceID = attr.Value
			case "text":
				n.Text = attr.Value
			case "content-desc":
				n.Desc = strings.TrimSpace(attr.Value)
			case "bounds":
				bounds = attr.Value
			case "clickable":
				n.Clickable = attr.Value == "true"
			case "password":
				n.Password = attr.Value == "true"
			case "focused":
				n.Focused = attr.Value == "true"
			}
		}
		m := boundsRe.FindStringSubmatch(bounds)
		if len(m) != 5 {
			continue
		}
		n.Bounds.X1, _ = strconv.Atoi(m[1])
		n.Bounds.Y1, _ = strconv.Atoi(m[2])
		n.Bounds.X2, _ = strconv.Atoi(m[3])
		n.Bounds.Y2, _ = strconv.Atoi(m[4])
		nodes = append(nodes, n)
	}
	return nodes
}

// Nodes dumps the current screen and parses it.
func (c *Client) Nodes() ([]Node, error) {
	dump, err := c.DumpUI(5)
	if err != nil {
		return nil, err
	}
	return ParseNodes(dump), nil
}

func boundsArea(bounds string) int {
	m := boundsRe.FindStringSubmatch(bounds)
	if len(m) != 5 {
		return 0
	}
	x1, _ := strconv.Atoi(m[1])
	y1, _ := strconv.Atoi(m[2])
	x2, _ := strconv.Atoi(m[3])
	y2, _ := strconv.Atoi(m[4])
	w := x2 - x1
	h := y2 - y1
	if w < 0 {
		w = -w
	}
	if h < 0 {
		h = -h
	}
	return w * h
}

func boundsCenter(bounds string) (int, int, bool) {
	m := boundsRe.FindStringSubmatch(bounds)
	if len(m) != 5 {
		return 0, 0, false
	}
	x1, _ := strconv.Atoi(m[1])
	y1, _ := strconv.Atoi(m[2])
	x2, _ := strconv.Atoi(m[3])
	y2, _ := strconv.Atoi(m[4])
	return (x1 + x2) / 2, (y1 + y2) / 2, true
}
