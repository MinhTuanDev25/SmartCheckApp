package people

import (
	"os"
	"strings"
	"testing"

	"github.com/appbip/appbip/internal/adb"
)

// Dump thật từ Vsmart Active 1+ (1080×2260), màn đăng nhập People HDBank.
func loadNodes(t *testing.T, name string) []adb.Node {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return adb.ParseNodes(string(data))
}

func testRunner() *Runner {
	return &Runner{screenWidth: refScreenWidth, screenHeight: refScreenHeight}
}

func TestFindLoginForm_Empty(t *testing.T) {
	f, ok := testRunner().findLoginForm(loadNodes(t, "login_empty.xml"))
	if !ok {
		t.Fatal("login form not found")
	}
	if f.how != "nhãn" {
		t.Fatalf("how = %q, want nhãn", f.how)
	}
	if f.user.Bounds != rect(95, 901, 896, 993) || f.user.Password {
		t.Fatalf("user = %+v", f.user)
	}
	if f.pass.Bounds != rect(95, 1108, 896, 1200) || !f.pass.Password {
		t.Fatalf("pass = %+v", f.pass)
	}
	if f.button == nil || f.button.Bounds != rect(46, 1238, 1034, 1376) {
		t.Fatalf("button = %+v", f.button)
	}
	if f.eye == nil || f.eye.Bounds != rect(893, 1042, 985, 1203) {
		t.Fatalf("eye = %+v", f.eye)
	}
	if ok, _ := fieldHolds(f.user, LoginUsername); ok {
		t.Fatal("empty username must not match")
	}
}

func TestFindLoginForm_MaskedAndRevealed(t *testing.T) {
	f, ok := testRunner().findLoginForm(loadNodes(t, "login_masked.xml"))
	if !ok {
		t.Fatal("login form not found")
	}
	if ok, verified := fieldHolds(f.user, LoginUsername); !ok || !verified {
		t.Fatalf("username %q should match verified", f.user.Text)
	}
	// "•••••" (5) ≠ độ dài mật khẩu thật → phải gõ lại.
	if ok, _ := fieldHolds(f.pass, LoginPassword); ok {
		t.Fatal("5 bullets must not match password")
	}
	if ok, verified := fieldHolds(f.pass, "abcde"); !ok || verified {
		t.Fatal("same-length bullets: match but unverified")
	}

	f, ok = testRunner().findLoginForm(loadNodes(t, "login_revealed.xml"))
	if !ok {
		t.Fatal("revealed form not found")
	}
	if f.pass.Password || f.pass.Text != "abc@@" {
		t.Fatalf("revealed pass = %+v", f.pass)
	}
	if ok, verified := fieldHolds(f.pass, "abc@@"); !ok || !verified {
		t.Fatal("revealed password should match verified")
	}
	if ok, _ := fieldHolds(f.pass, LoginPassword); ok {
		t.Fatal("wrong revealed password must not match")
	}
}

func TestFindLoginForm_NoLabels(t *testing.T) {
	// App đổi nhãn: vẫn nhận ra nhờ password=true + EditText phía trên.
	nodes := loadNodes(t, "login_empty.xml")
	for i := range nodes {
		if !nodes[i].IsEditText() {
			nodes[i].Text, nodes[i].Desc = "", ""
		}
	}
	f, ok := testRunner().findLoginForm(nodes)
	if !ok {
		t.Fatal("login form not found without labels")
	}
	if f.how != "thuộc tính" || f.user.Bounds.Y1 != 901 || f.pass.Bounds.Y1 != 1108 {
		t.Fatalf("how=%q user=%+v pass=%+v", f.how, f.user, f.pass)
	}
	if f.button != nil {
		t.Fatal("button has no label — expect coords fallback")
	}
}

func TestFindLoginForm_NotLoginScreen(t *testing.T) {
	// Hai ô nhập bình thường, không nhãn / password / nút Đăng nhập → không phải màn đăng nhập.
	nodes := []adb.Node{
		{Class: "android.widget.EditText", Bounds: rect(0, 100, 500, 200)},
		{Class: "android.widget.EditText", Bounds: rect(0, 300, 500, 400)},
		{Class: "android.widget.TextView", Text: "Tìm kiếm", Bounds: rect(0, 500, 500, 600)},
	}
	if _, ok := testRunner().findLoginForm(nodes); ok {
		t.Fatal("must not treat generic form as login")
	}
}

func TestLoginButtonNotUsernameLabel(t *testing.T) {
	// "Tên đăng nhập" chứa "đăng nhập" — không được nhận nhầm là nút.
	if labelIn(adb.Node{Text: "Tên đăng nhập"}, loginButtonLabels) {
		t.Fatal("username label matched as login button")
	}
	if !labelIn(adb.Node{Desc: "Đăng nhập"}, loginButtonLabels) || !labelIn(adb.Node{Text: "Đăng nhập "}, loginButtonLabels) {
		t.Fatal("login button label not matched")
	}
	if strings.Contains(describeValue(adb.Node{Text: LoginPassword}, true), LoginPassword) {
		t.Fatal("password leaked into log text")
	}
}

func rect(x1, y1, x2, y2 int) adb.Rect {
	return adb.Rect{X1: x1, Y1: y1, X2: x2, Y2: y2}
}

func TestFindConnectErrorRetry(t *testing.T) {
	btn, ok := findConnectErrorRetry(loadNodes(t, "connect_error.xml"))
	if !ok || btn == nil {
		t.Fatal("connect error popup / Thử lại not found")
	}
	if btn.Bounds != rect(813, 1154, 1005, 1298) {
		t.Fatalf("Thử lại = %+v", btn.Bounds)
	}
	if _, ok := findConnectErrorRetry(loadNodes(t, "login_empty.xml")); ok {
		t.Fatal("no popup on plain login screen")
	}
}
