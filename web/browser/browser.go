// Package browser contains the server-rendered (livepage) web UIs of secai,
// built with go-app components. The components are bound to the local agent
// machine, just like the TUI, and are served by the local web server.
package browser

import (
	"context"
	_ "embed"
	"fmt"
	"html"
	"net/http"
	"time"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	. "github.com/pancsta/go-app/pkg/app"
	"github.com/pancsta/livepage"

	"github.com/pancsta/secai/shared"
	ssbase "github.com/pancsta/secai/states"
)

//go:embed browser.js
var browserJS string

var ssA = ssbase.AgentBaseStates

var AppClass = "p-4"

// ///// ///// /////

// ///// PAGES

// ///// ///// /////

const (
	// DefaultDashPrefix is the default URL prefix of the dashboard.
	DefaultDashPrefix = ""
	// DefaultAgentUIPrefix is the default URL prefix of the agent UI.
	DefaultAgentUIPrefix = "/agent"
	// defaultDebounce is the default delay of pushing HTML to the clients.
	defaultDebounce = 100 * time.Millisecond
)

// Model is the local agent model rendered by the web UIs. It's implemented by
// [shared.AgentAPI].
type Model interface {
	Mach() *am.Machine
	ConfigBase() *shared.Config
	Store() *shared.AgentStore
	Msgs() []*shared.Msg
	Stories() []shared.StoryInfo
	Actions() []shared.ActionInfo
	Splash() string
}

// Opts are the options of [NewPages].
type Opts struct {
	// DashPrefix is the URL prefix of the dashboard. Defaults to the root.
	DashPrefix string
	// AgentUIPrefix is the URL prefix of the agent UI. Defaults to
	// [DefaultAgentUIPrefix].
	AgentUIPrefix string
	// Debounce is the delay of pushing HTML to the clients.
	Debounce time.Duration
}

// Pages are the server-rendered web UIs of an agent. They read the model
// directly, are bound to its machine, and are served by the local web server.
// TODO state: UIDashRender, UIAgentRender
type Pages[D livepage.CompoLiveApi, A livepage.CompoLiveApi] struct {
	Dashboard *livepage.Page[D]
	AgentUI   *livepage.Page[A]

	mach          *am.Machine
	dashBind      string
	agentBind     string
	dashPrefix    string
	agentUIPrefix string
}

// NewPages creates the web UIs for the passed model. The UIs read the model
// directly and refresh on transitions of its machine.
func NewPages(ctx context.Context, model Model, opts Opts) (*Pages[*Dashboard, *AgentUI], error) {
	dash := &Dashboard{
		BasePage:    NewBasePage(model),
		FormBackend: "openai",
	}
	agentUI := &AgentUI{BasePage: NewBasePage(model)}

	return NewPagesCustom(ctx, model, dash, agentUI, opts)
}

// NewPagesCustom creates the web UIs for custom components. The components
// should embed [Dashboard] and [AgentUI]
// and can override their Render methods.
func NewPagesCustom[D livepage.CompoLiveApi, A livepage.CompoLiveApi](
	ctx context.Context, model Model, dash D, agentUI A, opts Opts,
) (*Pages[D, A], error) {
	//

	if opts.DashPrefix == "/" {
		opts.DashPrefix = DefaultDashPrefix
	}
	if opts.AgentUIPrefix == "" {
		opts.AgentUIPrefix = DefaultAgentUIPrefix
	}
	if opts.Debounce <= 0 {
		opts.Debounce = defaultDebounce
	}
	pageOpts := func(prefix, bodyClass string) livepage.Opts {
		return livepage.Opts{
			Prefix:   prefix,
			Debounce: opts.Debounce,
			HtmlPage: htmlPage(model, bodyClass),
			DiffDom:  true,
		}
	}

	// dashboard
	dashPage, err := livepage.New(ctx, dash, pageOpts(opts.DashPrefix, AppClass))
	if err != nil {
		return nil, err
	}
	dashBind, err := model.Mach().HandlersBind(dash, am.BindOpts{Id: "browser.dash"})
	if err != nil {
		dashPage.Dispose()
		return nil, err
	}

	// agent UI
	agentPage, err := livepage.New(ctx, agentUI,
		pageOpts(opts.AgentUIPrefix, "h-screen w-screen overflow-hidden "+AppClass))
	if err != nil {
		_ = model.Mach().HandlersDetach(dashBind)
		dashPage.Dispose()
		return nil, err
	}
	agentBind, err := model.Mach().HandlersBind(agentUI, am.BindOpts{Id: "browser.agentui"})
	if err != nil {
		agentPage.Dispose()
		_ = model.Mach().HandlersDetach(dashBind)
		dashPage.Dispose()
		return nil, err
	}

	return &Pages[D, A]{
		Dashboard:     dashPage,
		AgentUI:       agentPage,
		mach:          model.Mach(),
		dashBind:      dashBind,
		agentBind:     agentBind,
		dashPrefix:    opts.DashPrefix,
		agentUIPrefix: opts.AgentUIPrefix,
	}, nil
}

// Mount mounts the pages on the passed local mux.
func (p *Pages[D, A]) Mount(mux *http.ServeMux) {
	mux.Handle(p.dashPrefix+"/", p.Dashboard.NewHandler())
	mux.Handle(p.agentUIPrefix+"/", p.AgentUI.NewHandler())
}

// Dispose stops the pages and detaches their machine handlers.
func (p *Pages[D, A]) Dispose() {
	if p.Dashboard != nil {
		p.Dashboard.Dispose()
	}
	if p.AgentUI != nil {
		p.AgentUI.Dispose()
	}
	_ = p.mach.HandlersDetach(p.dashBind)
	_ = p.mach.HandlersDetach(p.agentBind)
}

// valueTo captures the value forwarded by a livepage DOM event.
func valueTo(field *string) EventHandler {
	return func(_ Context, e Event) {
		*field = e.Data["value"]
	}
}

// toRef dumps a reference to a DOM node for further processing in a defer. It
// keeps the DOM chain in one piece.
func toRef[T UI](target *T, elem T) T {
	return livepage.ToRef(target, elem)
}

// htmlPage wraps the rendered component into a whole HTML document and loads
// the shared styles, chart, and livepage hooks.
func htmlPage(model Model, bodyClass string) func(body string) string {
	return func(body string) string {
		cfg := model.ConfigBase()
		title := html.EscapeString(cfg.Agent.Label)
		pre := "/web/assets/deps/"

		return `<!DOCTYPE html>
<html lang="en" data-theme="vscode" class="bg-base-300">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + title + `</title>
<style>
html, body { height: 100%; margin: 0; }
*, *::before, *::after { box-sizing: border-box; }
</style>
<link rel="stylesheet" href="` + pre + `flyonui.css">
<link rel="stylesheet" href="` + pre + `tailwind.css">
<style>
[data-theme=vscode] {
  color-scheme: dark;
  --color-base-100: #1e1e1e;
  --color-base-200: #252526;
  --color-base-300: #333333;
  --color-base-content: #cccccc;
  --color-primary: #0e639c;
  --color-primary-content: #ffffff;
  --color-secondary: #3a3d41;
  --color-secondary-content: #cccccc;
  --color-accent: #007acc;
  --color-accent-content: #ffffff;
  --color-neutral: #cccccc;
  --color-neutral-content: #1e1e1e;
  --color-info: #3794ff;
  --color-info-content: #ffffff;
  --color-success: #89d185;
  --color-success-content: #1e1e1e;
  --color-warning: #cca700;
  --color-warning-content: #1e1e1e;
  --color-error: #f48771;
  --color-error-content: #1e1e1e;
  --radius-selector: 2px;
  --radius-field: 2px;
  --radius-box: 4px;
  --border: 1px;
  --depth: 0;
  --noise: 0;
}
.chat .chat-bubble.bubble-user {
  background-color: #a8c7fa;
  color: #1e1e1e;
}
.chat .chat-bubble.bubble-assistant {
  background-color: #b7e1cd;
  color: #1e1e1e;
}
.chat .chat-bubble.bubble-narrator {
  background-color: #f3e5ab;
  color: #1e1e1e;
}
.chat .chat-bubble.bubble-system {
  background-color: #f4c2c2;
  color: #1e1e1e;
}
</style>
<script src="` + pre + `chart.js"></script>
<script src="` + pre + `utils.js"></script>
</head>
<body class="bg-base-300 ` + bodyClass + `">` + body + `
<script src="` + pre + `flyonui.js"></script>
<script>` + browserJS + `</script>
<script>` + livepageJS + `</script>
</body>
</html>`
	}
}

// livepageJS bridges the livepage DOM morphs with the browser-only JS helpers
// in browser.js (chart, scroll, and form field drafts).
const livepageJS = `
(function () {
  function msgs() { return document.getElementById('msgs') }

  var stick = true
  document.addEventListener('scroll', function (e) {
    var m = msgs()
    if (m && e.target === m) {
      stick = m.scrollHeight - m.scrollTop - m.clientHeight < 40
    }
  }, true)

  // the clock chart is updated from the server-rendered JSON
  function clock() {
    var canvas = document.getElementById('clockmoji')
    if (!canvas) { return }
    if (!window.clockmojiChart || window.clockmojiChart.canvas !== canvas) {
      if (window.clockmojiChart) { window.clockmojiChart.destroy() }
      window.clockmojiChart = null
      clockmojiInit()
    }
    var diff
    try {
      diff = JSON.parse(canvas.getAttribute('data-diff'))
    } catch (e) {
      return
    }
    if (diff && diff.length) { clockmojiUpdate(diff) }
  }

  // form values live in the DOM only, so morphs reset and drafts restore them
  function isField(el) {
    if (!el) { return false }
    if (el.tagName === 'TEXTAREA') { return true }
    if (el.tagName !== 'INPUT') { return false }
    var t = (el.getAttribute('type') || 'text').toLowerCase()
    return t === 'text' || t === 'password' || t === 'url' ||
      t === 'email' || t === 'search' || t === 'tel' || t === 'number'
  }

  function fields() {
    // server-side resets
    var els = document.querySelectorAll('[data-reset]')
    for (var i = 0; i < els.length; i++) {
      var resetEl = els[i]
      var gen = resetEl.getAttribute('data-reset')
      if (resetEl.__lpReset !== gen) {
        resetEl.__lpReset = gen
        if (gen !== '0') {
          resetEl.value = ''
          resetEl.__lpValue = ''
        }
      }
    }

    // unsent drafts
    els = document.querySelectorAll('input, textarea')
    for (var j = 0; j < els.length; j++) {
      var el = els[j]
      if (!isField(el)) { continue }
      if (el.__lpValue !== undefined && el.value !== el.__lpValue) {
        el.value = el.__lpValue
      }
    }
  }

  function draft(e) {
    var t = e && e.target
    if (isField(t)) { t.__lpValue = t.value }
  }

  document.addEventListener('input', draft, true)
  document.addEventListener('change', draft, true)

  window.addEventListener('livepage:morph', function () {
    var m = msgs()
    if (m && stick) { m.scrollTop = m.scrollHeight }
    fields()
    clock()
  })

  fields()
  clock()
})()
`

// ///// ///// /////

// ///// PAGE BASE

// ///// ///// /////

// BasePage is the base for the server-rendered web UIs. It binds the go-app
// component to the local agent machine.
type BasePage struct {
	livepage.Compo

	model Model
}

// NewBasePage creates a base page bound to the model. It's meant for custom
// components embedding [Dashboard] or [AgentUI].
func NewBasePage(model Model) BasePage {
	return BasePage{model: model}
}

// Mach returns the local agent machine.
func (p *BasePage) Mach() *am.Machine {
	return p.model.Mach()
}

// Ready returns true when the agent machine has started.
func (p *BasePage) Ready() bool {
	return p.model.Mach().Is1(ssA.Start)
}

// Spinner returns a loading indicator.
func (p *BasePage) Spinner() UI {
	return Span().Class("loading loading-spinner loading-lg")
}

// barState returns the width style and the label of a progress bar.
func barState(value, max int) (width, label string) {
	if max <= 0 {
		return "0%", "0 / 0"
	}
	if value < 0 {
		value = 0
	}
	pct := float64(value) / float64(max) * 100
	if pct > 100 {
		pct = 100
	}

	return fmt.Sprintf("%.0f%%", pct), fmt.Sprintf("%d / %d", value, max)
}

// ///// ///// /////

// ///// DASHBOARD

// ///// ///// /////

// Dashboard is the web dashboard, bound to the local agent machine.
type Dashboard struct {
	BasePage

	// Dashboard state
	FormBackend string
	FormKey     string
	FormURL     string
	FormModel   string
}

var _ livepage.CompoLiveApi = &Dashboard{}

var _ = am.StateAny

// AnyState re-renders the page on transitions of the local machine.
func (d *Dashboard) AnyState(e *am.Event) {
	// ignore health-only txs
	called := e.Transition().TimeIndexTimeDiff()
	if called.Any1(ssA.Healthcheck, ssA.Heartbeat) {
		return
	}

	d.Livepage().HRefresh()
}

// ///// ///// /////

// ///// AGENT UI

// ///// ///// /////

// AgentUI is the web agent UI, bound to the local agent machine.
type AgentUI struct {
	BasePage

	// Agent UI state
	formPrompt    string
	promptReset   int
	buttonClicked string
}

var _ livepage.CompoLiveApi = &AgentUI{}

var _ = am.StateAny

// AnyState re-renders the page on transitions of the local machine.
func (a *AgentUI) AnyState(e *am.Event) {
	// ignore health-only txs
	called := e.Transition().TimeIndexTimeDiff()
	if called.Any1(ssA.Healthcheck, ssA.Heartbeat) {
		return
	}

	a.Livepage().HRefresh()
}
