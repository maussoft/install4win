//go:build windows

// Package ui is the window of install4win: a wizard of three pages. The
// first says what is going to happen, the second lists the apps of the
// series to install and the third shows the work being done.
package ui

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/install4win/internal/suite"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

const appName = "install4win"

// repoURL is the page of install4win on GitHub.
var repoURL = suite.RepoURL(appName)

// The pages of the wizard.
const (
	pageWelcome = iota
	pageInstall
	pageWork
)

// App is the window and what it knows.
type App struct {
	version string
	demo    bool
	be      backend

	wnd       *ui.Main
	title     *ui.Static
	subtitle  *ui.Static
	welcome   *ui.Static
	link      *ui.Static
	installs  *ui.ListView
	all, none *ui.Button
	count     *ui.Static
	progress  *ui.ProgressBar
	log       *ui.Edit
	alpha     *ui.Static
	back      *ui.Button
	next      *ui.Button

	titleFont uintptr

	page int
	apps []suite.App // the rows of installs

	working   bool
	done      bool
	cancel    context.CancelFunc
	closeDone bool // close the window when the work stops
}

// Run shows the window until it is closed.
func Run(version string, demoMode bool) int {
	initTheme()
	a := &App{version: version, demo: demoMode}
	if demoMode {
		a.be = demo{}
	} else {
		a.be = &real{client: &suite.Client{
			HTTP:      &http.Client{Timeout: 10 * time.Minute},
			UserAgent: appName + "/" + version,
		}}
	}
	title := appName + " " + version + " (alpha)"
	if demoMode {
		title += " - demo, nothing is changed"
	}
	o := ui.OptsMain().
		Title(title).
		ClassName(appName).
		Size(ui.Dpi(760, 560)).
		Style(co.WS_CAPTION | co.WS_SYSMENU | co.WS_CLIPCHILDREN | co.WS_BORDER |
			co.WS_MINIMIZEBOX | co.WS_MAXIMIZEBOX | co.WS_SIZEBOX).
		ClassBrush(win.HBRUSH(solidBrush(colors.dialog)))
	if hasIcon() {
		o.ClassIconId(1)
	}
	a.wnd = ui.NewMain(o)
	a.build()
	a.events()
	return a.wnd.RunAsMain()
}

// build makes the controls. They are all there from the start; a page
// shows some of them.
func (a *App) build() {
	w := a.wnd
	static := func(x, y, cx, cy int, lay ui.LAY, style co.SS) *ui.Static {
		return ui.NewStatic(w, ui.OptsStatic().Position(ui.Dpi(x, y)).Size(ui.Dpi(cx, cy)).
			Layout(lay).CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX|style))
	}
	a.title = static(24, 16, 712, 36, ui.LAY_RESIZE_HOLD, 0)
	a.subtitle = static(24, 56, 712, 40, ui.LAY_RESIZE_HOLD, 0)

	a.welcome = static(24, 104, 712, 210, ui.LAY_RESIZE_HOLD, 0)
	a.link = ui.NewStatic(w, ui.OptsStatic().Text(strings.TrimPrefix(repoURL, "https://")).
		Position(ui.Dpi(24, 320)).Size(ui.Dpi(240, 20)).
		CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX|co.SS_NOTIFY))

	a.installs = ui.NewListView(w, ui.OptsListView().Position(ui.Dpi(24, 104)).Size(ui.Dpi(712, 330)).
		Layout(ui.LAY_RESIZE_RESIZE).
		CtrlStyle(co.LVS_REPORT|co.LVS_NOSORTHEADER|co.LVS_SHOWSELALWAYS|co.LVS_SINGLESEL).
		CtrlExStyle(co.LVS_EX_CHECKBOXES|co.LVS_EX_FULLROWSELECT|co.LVS_EX_DOUBLEBUFFER|co.LVS_EX_LABELTIP).
		Column("App", ui.DpiX(100)).Column("What it is", ui.DpiX(330)).
		Column("Instead of", ui.DpiX(150)).Column("Now", ui.DpiX(110)))
	a.all = ui.NewButton(w, ui.OptsButton().Text("Select &all").Position(ui.Dpi(24, 442)).
		Width(ui.DpiX(100)).Layout(ui.LAY_HOLD_MOVE))
	a.none = ui.NewButton(w, ui.OptsButton().Text("Select &none").Position(ui.Dpi(132, 442)).
		Width(ui.DpiX(100)).Layout(ui.LAY_HOLD_MOVE))
	a.count = static(244, 447, 492, 20, ui.LAY_RESIZE_MOVE, 0)

	a.progress = ui.NewProgressBar(w, ui.OptsProgressBar().Position(ui.Dpi(24, 104)).Size(ui.Dpi(712, 20)).
		Layout(ui.LAY_RESIZE_HOLD))
	a.log = ui.NewEdit(w, ui.OptsEdit().Position(ui.Dpi(24, 136)).Width(ui.DpiX(712)).Height(ui.DpiY(360)).
		Layout(ui.LAY_RESIZE_RESIZE).
		CtrlStyle(co.ES_MULTILINE|co.ES_READONLY|co.ES_AUTOVSCROLL|co.ES_NOHIDESEL).
		WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_VSCROLL))

	a.alpha = static(24, 510, 480, 30, ui.LAY_RESIZE_MOVE, co.SS_CENTERIMAGE)
	a.back = ui.NewButton(w, ui.OptsButton().Text("< &Back").Position(ui.Dpi(528, 512)).
		Width(ui.DpiX(100)).Layout(ui.LAY_MOVE_MOVE))
	a.next = ui.NewButton(w, ui.OptsButton().Text("&Next >").Position(ui.Dpi(636, 512)).
		Width(ui.DpiX(100)).Layout(ui.LAY_MOVE_MOVE).CtrlStyle(co.BS_DEFPUSHBUTTON))
}

func (a *App) events() {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		lf := messageFont()
		lf.Height = lf.Height * 7 / 4
		lf.Weight = 600
		a.titleFont = createFont(&lf)
		a.title.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(a.titleFont), 1)
		a.alpha.Hwnd().SetWindowText("   Alpha: the 4win series is not complete yet. Check the list before you start.")
		a.welcome.Hwnd().SetWindowText(welcomeText)
		a.fillInstalls()
		themeWindow(a.wnd.Hwnd())
		a.show(pageWelcome)
		return 0
	})
	on.WmDestroy(func() { deleteObject(a.titleFont) })
	on.WmCtlColorStatic(func(p ui.WmCtlColor) win.HBRUSH {
		back, text := colors.dialog, colors.text
		switch p.HwndControl() {
		case a.alpha.Hwnd():
			back, text = colors.warnBack, colors.warnText
		case a.log.Hwnd():
			back = colors.field
		case a.subtitle.Hwnd(), a.count.Hwnd():
			text = colors.dim
		case a.link.Hwnd():
			text = colors.accent
		}
		procSetTextColor.Call(uintptr(p.Hdc()), uintptr(text))
		procSetBkColor.Call(uintptr(p.Hdc()), uintptr(back))
		return win.HBRUSH(solidBrush(back))
	})
	on.Wm(co.WM(wmSettingChange), func(p ui.Wm) uintptr {
		if p.LParam != 0 && windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p.LParam))) == "ImmersiveColorSet" && loadTheme() {
			procSetClassLongPtrW.Call(uintptr(a.wnd.Hwnd()), ^uintptr(9), solidBrush(colors.dialog)) // GCLP_HBRBACKGROUND (-10)
			themeWindow(a.wnd.Hwnd())
		}
		return 0
	})
	on.WmClose(func() {
		if a.working {
			if !ui.MsgOkCancel(a.wnd, appName, "Stop?",
				"install4win stops after the app it is installing now. What is installed stays installed.", "Stop") {
				return
			}
			a.closeDone = true
			a.cancel()
			a.next.Hwnd().EnableWindow(false)
			a.logLine("Stopping after this app...")
			return
		}
		a.wnd.Hwnd().DestroyWindow()
	})
	a.link.On().StnClicked(func() { openURL(a.wnd.Hwnd(), repoURL) })
	on.WmSetCursor(func(p ui.WmSetCursor) bool {
		if p.Hwnd() == a.link.Hwnd() {
			procSetCursor.Call(loadCursor(idcHand))
			return true
		}
		return a.wnd.Hwnd().DefWindowProc(co.WM_SETCURSOR, p.Raw.WParam, p.Raw.LParam) != 0
	})
	a.back.On().BnClicked(func() {
		if a.page == pageInstall {
			a.show(pageWelcome)
		}
	})
	a.next.On().BnClicked(a.onNext)
	a.all.On().BnClicked(func() { a.checkAll(true) })
	a.none.On().BnClicked(func() { a.checkAll(false) })
	a.installs.On().LvnItemChanged(func(_ *win.NMLISTVIEW) { a.updateCount() })
}

const welcomeText = `install4win installs the apps of the 4win series that you choose: small and free, without account, ads or AI. They take the place of Notepad, Paint, Photos, the Snipping Tool, WordPad and more.

Each app is downloaded from its latest release on GitHub, checked against its signature and installed for all users. Afterwards the apps are in the Start menu, and each updates itself with Check for updates in its menu.

On a new Windows, run clean4win first: it removes the apps that came with Windows, such as the ones these apps take the place of.`

// show goes to a page.
func (a *App) show(page int) {
	a.page = page
	vis := func(on bool, ctrls ...interface{ Hwnd() win.HWND }) {
		for _, c := range ctrls {
			if on {
				c.Hwnd().ShowWindow(co.SW_SHOW)
			} else {
				c.Hwnd().ShowWindow(co.SW_HIDE)
			}
		}
	}
	vis(page == pageWelcome, a.welcome, a.link)
	vis(page == pageInstall, a.installs, a.all, a.none, a.count)
	vis(page == pageWork, a.progress, a.log)
	a.back.Hwnd().EnableWindow(page == pageInstall)
	a.next.Hwnd().EnableWindow(true)
	a.next.SetText("&Next >")

	switch page {
	case pageWelcome:
		a.setTitle("Install 4win apps", "Small, free apps for Windows, without account, ads or AI.")
	case pageInstall:
		a.setTitle("Choose the apps", "The selected apps are downloaded from GitHub and installed for all users. The column \"Instead of\" tells which app of Windows each one replaces.")
		a.next.SetText("&Install")
	case pageWork:
		a.setTitle("Installing", "This takes a few minutes.")
		a.back.Hwnd().EnableWindow(false)
		a.next.Hwnd().EnableWindow(false)
	}
	a.updateCount()
}

func (a *App) setTitle(title, sub string) {
	a.title.Hwnd().SetWindowText(title)
	a.subtitle.Hwnd().SetWindowText(sub)
}

func (a *App) onNext() {
	switch a.page {
	case pageWelcome:
		a.show(pageInstall)
	case pageInstall:
		a.start()
	case pageWork:
		if a.done {
			a.wnd.Hwnd().DestroyWindow()
		}
	}
}

func (a *App) fillInstalls() {
	a.apps = suite.Apps
	have := a.be.Installed()
	for i, app := range a.apps {
		now := "-"
		v, installed := have[app.Name]
		if installed {
			now = v + " installed"
		}
		a.installs.AddItem(app.Name, app.Description, app.Replaces, now)
		setChecked(a.installs, i, app.Selected && !installed)
	}
}

func (a *App) checkAll(on bool) {
	for i := range a.installs.ItemCount() {
		setChecked(a.installs, i, on)
	}
}

func (a *App) updateCount() {
	if a.page != pageInstall {
		return
	}
	l := a.installs
	a.count.Hwnd().SetWindowText(fmt.Sprintf("%d of %d selected", len(checkedRows(l)), l.ItemCount()))
}

// checked reports whether the box of a row is checked.
func checked(l *ui.ListView, i int) bool {
	r, _ := l.Hwnd().SendMessage(co.LVM_GETITEMSTATE, win.WPARAM(i), win.LPARAM(co.LVIS_STATEIMAGEMASK))
	return (r>>12)&0xf == 2
}

// setChecked checks or unchecks the box of a row.
func setChecked(l *ui.ListView, i int, on bool) {
	state := co.LVIS(1 << 12)
	if on {
		state = co.LVIS(2 << 12)
	}
	lvi := win.LVITEM{State: state, StateMask: co.LVIS_STATEIMAGEMASK}
	l.Hwnd().SendMessage(co.LVM_SETITEMSTATE, win.WPARAM(i), win.LPARAM(unsafe.Pointer(&lvi)))
}

func checkedRows(l *ui.ListView) []int {
	var rows []int
	for i := range l.ItemCount() {
		if checked(l, i) {
			rows = append(rows, i)
		}
	}
	return rows
}

// start asks once more, and does the work.
func (a *App) start() {
	var inst []string
	for _, i := range checkedRows(a.installs) {
		inst = append(inst, a.apps[i].Name)
	}
	if len(inst) == 0 {
		ui.MsgOk(a.wnd, appName, "Nothing selected", "Select an app to install, or close install4win.")
		return
	}
	body := fmt.Sprintf("%s downloaded from GitHub and installed for all users.",
		plural(len(inst), "app is", "apps are"))
	if !ui.MsgOkCancel(a.wnd, appName, "Install?", body, "Install") {
		return
	}
	a.show(pageWork)
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.working = true
	a.progress.SetRange(0, 100*len(inst))
	a.progress.SetPos(0)
	go a.work(ctx, inst)
}

func plural(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

// work installs the apps, on its own goroutine. It reaches the window
// through ui.
func (a *App) work(ctx context.Context, inst []string) {
	ui := func(fn func()) { a.wnd.UiThread(fn) }
	log := func(s string) { ui(func() { a.logLine(s) }) }
	setPos := func(p int) { ui(func() { a.progress.SetPos(p) }) }

	failed, installed := 0, 0
	log(fmt.Sprintf("Installing %s:", plural(len(inst), "app", "apps")))
	for i, name := range inst {
		if ctx.Err() != nil {
			break
		}
		base := i * 100
		version, err := a.be.Install(ctx, name, func(done, total int64) {
			if total > 0 {
				setPos(base + int(90*done/total))
			}
		})
		if err != nil {
			failed++
			log(fmt.Sprintf("  %s: not installed. %v", name, err))
		} else {
			installed++
			log(fmt.Sprintf("  %s %s: installed", name, version))
		}
		setPos(base + 100)
	}

	ui(func() {
		a.working, a.done = false, true
		if a.closeDone {
			a.wnd.Hwnd().DestroyWindow()
			return
		}
		a.logLine("")
		summary := fmt.Sprintf("Installed %d of %d.", installed, len(inst))
		if ctx.Err() != nil {
			summary = "Stopped. " + summary
		}
		a.logLine(summary)
		if failed > 0 {
			a.setTitle("Done, with problems", summary+" See the list for what went wrong; running install4win again tries those once more.")
			a.progress.SetState(co.PBST_ERROR)
		} else {
			a.setTitle("Done", summary+" The apps are in the Start menu.")
		}
		a.next.SetText("&Close")
		a.next.Hwnd().EnableWindow(true)
	})
}

// logLine adds a line at the end of the log.
func (a *App) logLine(s string) {
	h := a.log.Hwnd()
	n, _ := h.SendMessage(co.WM_GETTEXTLENGTH, 0, 0)
	h.SendMessage(co.EM_SETSEL, win.WPARAM(n), win.LPARAM(n))
	if n > 0 {
		s = "\r\n" + s
	}
	u, _ := syscall.UTF16FromString(s)
	h.SendMessage(co.EM_REPLACESEL, 0, win.LPARAM(unsafe.Pointer(&u[0])))
}

// openURL opens a web page in the browser of the user. install4win runs as
// administrator and the browser should not: Explorer, which does not,
// opens it.
func openURL(owner win.HWND, url string) {
	if !onWine {
		if root, err := windows.GetSystemWindowsDirectory(); err == nil {
			if exec.Command(filepath.Join(root, "explorer.exe"), url).Start() == nil {
				return
			}
		}
	}
	shellOpen(owner, url)
}
