package people

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/appbip/appbip/internal/adb"
)

// Tài khoản đăng nhập People HDBank (thay cho PIN cũ).
const (
	LoginUsername = "tuanntm2"
	LoginPassword = "Ntmt2502@@@@"

	// Bấm Đăng nhập xong chờ tối đa bấy nhiêu để rời màn đăng nhập (gọi mạng).
	LoginWaitTimeout = 30 * time.Second
	// Số lần xóa + gõ lại một ô trước khi bỏ cuộc.
	fieldMaxTries = 3
)

var (
	usernameLabels    = []string{"Tên đăng nhập", "Username", "User name"}
	passwordLabels    = []string{"Mật khẩu", "Password"}
	loginButtonLabels = []string{"Đăng nhập", "Login", "Log in", "Sign in"}
)

// Fallback tọa độ màn đăng nhập đo trên Vsmart Active 1+ 1080×2260.
// Ô tên [95,901][896,993], ô mật khẩu [95,1108][896,1200], nút Đăng nhập [46,1238][1034,1376].
var (
	UsernameField = [2]int{495, 947}
	PasswordField = [2]int{495, 1154}
	LoginButton   = [2]int{540, 1307}
)

type loginForm struct {
	user, pass adb.Node
	eye        *adb.Node // nút 👁 hiện/ẩn mật khẩu
	button     *adb.Node
	how        string // cách đã xác định 2 ô
}

// login điền tên đăng nhập + mật khẩu (kiểm tra giá trị đang có trước), rồi bấm Đăng nhập.
func (r *Runner) login(action string) error {
	if err := r.fillLoginField(action, "tên đăng nhập", LoginUsername, false); err != nil {
		r.saveMiss(action, "login_username")
		return err
	}
	if err := r.fillLoginField(action, "mật khẩu", LoginPassword, true); err != nil {
		r.saveMiss(action, "login_password")
		return err
	}

	// Bàn phím che nút Đăng nhập — tap theo bounds sẽ trúng bàn phím.
	fmt.Printf("[%s] hiding keyboard...\n", action)
	if err := r.adb.HideKeyboard(); err != nil {
		r.saveMiss(action, "login_keyboard")
		return fmt.Errorf("hide keyboard: %w", err)
	}
	r.adb.Sleep(800 * time.Millisecond)

	// Kiểm tra lần cuối ngay trước khi bấm.
	f, err := r.readLoginForm(action)
	if err != nil {
		r.saveMiss(action, "login_form")
		return err
	}
	if ok, _ := fieldHolds(f.user, LoginUsername); !ok {
		r.saveMiss(action, "login_username")
		return fmt.Errorf("tên đăng nhập bị đổi trước khi bấm Đăng nhập: %q", f.user.Text)
	}
	if ok, _ := fieldHolds(f.pass, LoginPassword); !ok {
		r.saveMiss(action, "login_password")
		return fmt.Errorf("mật khẩu bị đổi trước khi bấm Đăng nhập")
	}

	var bx, by int
	if f.button != nil {
		bx, by = f.button.Bounds.Center()
		fmt.Printf("[%s] tapping Đăng nhập (%q) at (%d, %d)\n", action, strings.TrimSpace(f.button.Label()), bx, by)
	} else {
		bx, by = r.pt(LoginButton)
		fmt.Printf("[%s] Đăng nhập label not found — tap fallback (%d, %d)\n", action, bx, by)
	}
	if err := r.adb.Tap(bx, by); err != nil {
		return fmt.Errorf("tap Đăng nhập: %w", err)
	}

	fmt.Printf("[%s] waiting to leave login screen (up to %s)...\n", action, LoginWaitTimeout)
	deadline := time.Now().Add(LoginWaitTimeout)
	for time.Now().Before(deadline) {
		r.adb.Sleep(2 * time.Second)
		nodes, err := r.screenNodes(action)
		if err != nil {
			continue
		}
		if _, ok := r.findLoginForm(nodes); !ok {
			fmt.Printf("[%s] logged in\n", action)
			return nil
		}
	}
	r.saveMiss(action, "login_submit")
	return fmt.Errorf("vẫn ở màn đăng nhập sau %s (sai tài khoản / mạng?)", LoginWaitTimeout)
}

// fillLoginField: đọc ô → đúng giá trị thì thôi; sai/trống thì xóa sạch, gõ lại, đọc lại.
func (r *Runner) fillLoginField(action, name, want string, secret bool) error {
	for try := 0; ; try++ {
		f, err := r.readLoginForm(action)
		if err != nil {
			return err
		}
		field := f.user
		if secret {
			field = f.pass
			// Bấm 👁 để đọc được mật khẩu thật thay vì chỉ thấy •••.
			if field.Password && f.eye != nil {
				ex, ey := f.eye.Bounds.Center()
				fmt.Printf("[%s] reveal password (eye at %d, %d)\n", action, ex, ey)
				if err := r.adb.Tap(ex, ey); err == nil {
					r.adb.Sleep(800 * time.Millisecond)
					if f2, err := r.readLoginForm(action); err == nil {
						f, field = f2, f2.pass
					}
				}
			}
		}

		ok, verified := fieldHolds(field, want)
		if ok {
			if verified {
				fmt.Printf("[%s] %s OK (%s)\n", action, name, f.how)
			} else {
				fmt.Printf("[%s] %s OK — chỉ khớp độ dài (ô đang che) (%s)\n", action, name, f.how)
			}
			return nil
		}
		if try >= fieldMaxTries {
			return fmt.Errorf("%s: đã gõ %d lần vẫn không khớp (hiện tại: %s)", name, fieldMaxTries, describeValue(field, secret))
		}

		fmt.Printf("[%s] %s hiện tại: %s — nhập lại (lần %d)\n", action, name, describeValue(field, secret), try+1)
		x, y := field.Bounds.Center()
		if err := r.adb.Tap(x, y); err != nil {
			return fmt.Errorf("focus %s: %w", name, err)
		}
		r.adb.Sleep(500 * time.Millisecond)
		if n := len([]rune(field.Text)); n > 0 {
			if err := r.adb.ClearFocusedField(n + 5); err != nil {
				return fmt.Errorf("clear %s: %w", name, err)
			}
			r.adb.Sleep(300 * time.Millisecond)
		}
		if err := r.adb.Text(want); err != nil {
			return fmt.Errorf("type %s: %w", name, err)
		}
		r.adb.Sleep(800 * time.Millisecond)
	}
}

// waitLoginOrHome chờ app load sau khi mở: true = màn đăng nhập, false = đã vào thẳng màn chính.
func (r *Runner) waitLoginOrHome(action string) (bool, error) {
	deadline := time.Now().Add(UIWaitTimeout)
	for time.Now().Before(deadline) {
		nodes, err := r.screenNodes(action)
		if err == nil {
			if f, ok := r.findLoginForm(nodes); ok {
				fmt.Printf("[%s] login screen found (%s)\n", action, f.how)
				return true, nil
			}
			if hasLabelContains(nodes, WifiMenuLabel) {
				return false, nil
			}
		}
		r.adb.Sleep(2 * time.Second)
	}
	r.saveMiss(action, "login_screen")
	return false, fmt.Errorf("login screen not shown (missing %q / %q)", usernameLabels[0], passwordLabels[0])
}

func (r *Runner) readLoginForm(action string) (loginForm, error) {
	nodes, err := r.screenNodes(action)
	if err != nil {
		return loginForm{}, fmt.Errorf("read login screen: %w", err)
	}
	f, ok := r.findLoginForm(nodes)
	if !ok {
		return loginForm{}, fmt.Errorf("login fields not found on screen")
	}
	return f, nil
}

// findLoginForm xác định 2 ô theo thứ tự tin cậy giảm dần:
//  1. nhãn: container có text/desc "Tên đăng nhập" / "Mật khẩu" bọc EditText
//  2. thuộc tính: EditText password=true; ô tên là EditText thường ngay phía trên
//  3. vị trí: đúng 2 EditText → trên là tên, dưới là mật khẩu
//  4. tọa độ đo sẵn (scale theo màn hình) — vẫn phải trúng một EditText
//
// Chỉ coi là màn đăng nhập khi có thêm dấu hiệu chắc chắn: thấy nhãn, ô password, hoặc nút Đăng nhập.
func (r *Runner) findLoginForm(nodes []adb.Node) (loginForm, bool) {
	var f loginForm
	var edits []adb.Node
	for _, n := range nodes {
		if n.IsEditText() {
			edits = append(edits, n)
		}
	}
	if len(edits) < 2 {
		return f, false
	}

	var userOK, passOK, byLabel bool
	for _, n := range nodes {
		if n.IsEditText() {
			continue
		}
		if !userOK && labelIn(n, usernameLabels) {
			f.user, userOK = editInside(edits, n.Bounds)
		}
		if !passOK && labelIn(n, passwordLabels) {
			f.pass, passOK = editInside(edits, n.Bounds)
		}
	}
	byLabel = userOK && passOK
	f.how = "nhãn"

	hasPasswordAttr := false
	for _, e := range edits {
		if e.Password {
			hasPasswordAttr = true
			if !passOK {
				f.pass, passOK = e, true
				f.how = "thuộc tính"
			}
			break
		}
	}
	if passOK && !userOK {
		f.user, userOK = editAbove(edits, f.pass)
		f.how = "thuộc tính"
	}

	if (!userOK || !passOK) && len(edits) == 2 {
		sorted := append([]adb.Node(nil), edits...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].Bounds.Y1 < sorted[j].Bounds.Y1 })
		f.user, f.pass = sorted[0], sorted[1]
		userOK, passOK = true, true
		f.how = "vị trí"
	}

	if !userOK || !passOK {
		ux, uy := r.pt(UsernameField)
		px, py := r.pt(PasswordField)
		if !userOK {
			f.user, userOK = editAt(edits, ux, uy)
		}
		if !passOK {
			f.pass, passOK = editAt(edits, px, py)
		}
		f.how = "tọa độ"
	}

	if !userOK || !passOK || f.user.Bounds == f.pass.Bounds || f.user.Bounds.Y1 >= f.pass.Bounds.Y1 {
		return loginForm{}, false
	}

	f.button = findLoginButton(nodes, f.pass)
	f.eye = findEyeToggle(nodes, f.pass)

	if !byLabel && !hasPasswordAttr && f.button == nil {
		return loginForm{}, false
	}
	return f, true
}

// fieldHolds: ô có đúng want không. verified=false khi ô đang che (chỉ so được độ dài).
func fieldHolds(n adb.Node, want string) (ok, verified bool) {
	if !n.Password {
		return n.Text == want, true
	}
	if n.Text == want {
		return true, true
	}
	got := []rune(n.Text)
	if len(got) != len([]rune(want)) {
		return false, false
	}
	for _, c := range got {
		if !strings.ContainsRune("•●*·", c) {
			return false, false
		}
	}
	return true, false
}

func describeValue(n adb.Node, secret bool) string {
	if n.Text == "" {
		return "trống"
	}
	if secret {
		return fmt.Sprintf("%d ký tự", len([]rune(n.Text)))
	}
	return fmt.Sprintf("%q", n.Text)
}

func labelIn(n adb.Node, labels []string) bool {
	v := adb.FoldVN(n.Label())
	if v == "" {
		return false
	}
	for _, l := range labels {
		if v == adb.FoldVN(l) {
			return true
		}
	}
	return false
}

func hasLabelContains(nodes []adb.Node, label string) bool {
	want := adb.FoldVN(label)
	for _, n := range nodes {
		if strings.Contains(adb.FoldVN(n.Text), want) || strings.Contains(adb.FoldVN(n.Desc), want) {
			return true
		}
	}
	return false
}

func editInside(edits []adb.Node, box adb.Rect) (adb.Node, bool) {
	for _, e := range edits {
		if box.ContainsCenter(e.Bounds) {
			return e, true
		}
	}
	return adb.Node{}, false
}

func editAt(edits []adb.Node, x, y int) (adb.Node, bool) {
	for _, e := range edits {
		b := e.Bounds
		if x >= b.X1 && x <= b.X2 && y >= b.Y1 && y <= b.Y2 {
			return e, true
		}
	}
	return adb.Node{}, false
}

// editAbove: EditText không phải password, nằm trên ô mật khẩu và gần nó nhất.
func editAbove(edits []adb.Node, pass adb.Node) (adb.Node, bool) {
	var best adb.Node
	found := false
	for _, e := range edits {
		if e.Password || e.Bounds.Y2 > pass.Bounds.Y1 {
			continue
		}
		if !found || e.Bounds.Y1 > best.Bounds.Y1 {
			best, found = e, true
		}
	}
	return best, found
}

// findLoginButton: nhãn đúng bằng "Đăng nhập" (không phải "Tên đăng nhập"), nằm dưới ô mật khẩu.
func findLoginButton(nodes []adb.Node, pass adb.Node) *adb.Node {
	var best *adb.Node
	for i := range nodes {
		n := nodes[i]
		if n.IsEditText() || !labelIn(n, loginButtonLabels) {
			continue
		}
		if _, y := n.Bounds.Center(); y <= pass.Bounds.Y2 {
			continue
		}
		if best == nil || (n.Clickable && !best.Clickable) ||
			(n.Clickable == best.Clickable && n.Bounds.Area() < best.Bounds.Area()) {
			best = &nodes[i]
		}
	}
	return best
}

// findEyeToggle: node bấm được, không nhãn, nằm cùng hàng và bên phải ô mật khẩu.
func findEyeToggle(nodes []adb.Node, pass adb.Node) *adb.Node {
	var best *adb.Node
	for i := range nodes {
		n := nodes[i]
		if n.IsEditText() || !n.Clickable || strings.TrimSpace(n.Label()) != "" {
			continue
		}
		x, y := n.Bounds.Center()
		if y < pass.Bounds.Y1 || y > pass.Bounds.Y2 || x < pass.Bounds.X2-20 {
			continue
		}
		if n.Bounds.Area() >= pass.Bounds.Area() {
			continue
		}
		if best == nil || n.Bounds.Area() < best.Bounds.Area() {
			best = &nodes[i]
		}
	}
	return best
}
