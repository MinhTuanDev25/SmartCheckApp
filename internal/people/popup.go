package people

import (
	"fmt"

	"github.com/appbip/appbip/internal/adb"
)

// Popup "Thông báo / Không thể kết nối tới hệ thống / THỬ LẠI".
// Không phải bước bắt buộc: có thì bấm THỬ LẠI, không có thì đi tiếp.
const (
	ConnectErrorText = "Không thể kết nối"
	connectRetryMax  = 3
)

var retryButtonLabels = []string{"Thử lại", "Retry"}

// findConnectErrorRetry: popup có đang hiện không, và nút THỬ LẠI (nil nếu không thấy nút).
func findConnectErrorRetry(nodes []adb.Node) (*adb.Node, bool) {
	if !hasLabelContains(nodes, ConnectErrorText) {
		return nil, false
	}
	var best *adb.Node
	for i := range nodes {
		n := nodes[i]
		if !labelIn(n, retryButtonLabels) {
			continue
		}
		if best == nil || (n.Clickable && !best.Clickable) {
			best = &nodes[i]
		}
	}
	if best == nil {
		for i := range nodes {
			if nodes[i].ResourceID == "android:id/button1" {
				return &nodes[i], true
			}
		}
	}
	return best, true
}

// screenNodes dump màn hình; dính popup mất kết nối thì bấm THỬ LẠI (tối đa connectRetryMax lần) rồi dump lại.
func (r *Runner) screenNodes(action string) ([]adb.Node, error) {
	for i := 0; ; i++ {
		nodes, err := r.adb.Nodes()
		if err != nil {
			return nil, err
		}
		btn, ok := findConnectErrorRetry(nodes)
		if !ok {
			return nodes, nil
		}
		if btn == nil {
			fmt.Printf("[%s] popup %q nhưng không thấy nút Thử lại\n", action, ConnectErrorText)
			return nodes, nil
		}
		if i >= connectRetryMax {
			fmt.Printf("[%s] popup %q vẫn còn sau %d lần Thử lại\n", action, ConnectErrorText, connectRetryMax)
			return nodes, nil
		}
		x, y := btn.Bounds.Center()
		fmt.Printf("[%s] popup %q — tap %q at (%d, %d)\n", action, ConnectErrorText, btn.Label(), x, y)
		if err := r.adb.Tap(x, y); err != nil {
			return nil, fmt.Errorf("tap %q: %w", btn.Label(), err)
		}
		r.wait()
	}
}

// dismissConnectError gỡ popup (nếu có) trước các bước tìm label / tap tọa độ.
func (r *Runner) dismissConnectError(action string) {
	_, _ = r.screenNodes(action)
}
