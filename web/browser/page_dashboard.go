package browser

import (
	"regexp"
	"strings"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	. "github.com/pancsta/go-app/pkg/app"

	"github.com/pancsta/secai/shared"
)

var httpToAnchorRe = regexp.MustCompile(`https?://\S+`)
var addAnchorClassRe = regexp.MustCompile(`<a`)

var AnchorUrls = true

// backends are the AI backend options of the config form.
var backends = []struct{ label, value string }{
	{"OpenAI", "openai"},
	{"DeepSeek", "deepseek"},
	{"Gemini", "gemini"},
	{"OpenAI compatible", "openai-compat"},
}

func (d *Dashboard) Render() UI {
	return If(!d.Ready(), d.Spinner).Else(d.renderPage)
}

func (d *Dashboard) renderPage() UI {
	return Div().Body(
		d.Header(),
		d.ConfigForm(),
		d.Splash(),
		d.Metrics(),
		d.Footer(),
	)
}

func (d *Dashboard) Header() UI {
	cfg := d.model.ConfigBase()
	class, label := d.configBadge()

	var errBadge HTMLDiv
	defer func() {
		if d.model.Mach().IsErr() {
			errBadge.Class("badge badge-soft badge-error").Text("Exception")
		}
	}()

	return Div().Body(
		H2().Class("card-title text-warning mb-5").Text(cfg.Agent.Label),
		Div().Class("card card-border bg-base-100 mb-5").Body(
			Div().Class("card-body").Body(
				Raw(fixHTMLAnchors("<div>"+cfg.Agent.IntroDash+"</div>")),
			),
			Div().Class("flex justify-end items-center gap-2 pb-3 pr-3").Body(
				toRef(&errBadge, Div()),
				Div().Class(class).Text(label),
			),
		),
	)
}

// configBadge returns the class and the label of the AI config badge.
func (d *Dashboard) configBadge() (class, label string) {
	mach := d.model.Mach()

	switch {
	case mach.Is1(ssA.ConfigValid):
		return "badge badge-soft badge-success", "AI Connected"
	case mach.Is1(ssA.ErrAI):
		return "badge badge-soft badge-error", "AI Config Error"
	default:
		return "badge badge-soft badge-primary", "AI Connecting..."
	}
}

func (d *Dashboard) ConfigForm() UI {
	mach := d.model.Mach()
	if mach.Is1(ssA.ConfigValid) || !mach.IsErr() {
		return nil
	}

	var (
		inKey   HTMLInput
		inURL   HTMLInput
		inModel HTMLInput
	)
	defer func() {
		inKey.Class("input " + validatorClass(d.FormKey)).
			Type("password").
			Required(true).
			Placeholder("API Key").
			Value(d.FormKey).
			OnChange(valueTo(&d.FormKey))

		if d.FormBackend != "openai-compat" {
			return
		}
		inURL.Class("input " + validatorClass(d.FormURL)).
			Type("url").
			Required(true).
			Placeholder("Base URL").
			Value(d.FormURL).
			OnChange(valueTo(&d.FormURL))
		inModel.Class("input").
			Required(true).
			Placeholder("Model name").
			Value(d.FormModel).
			OnChange(valueTo(&d.FormModel))
	}()
	compat := d.FormBackend == "openai-compat"

	return Form().Class("mb-5").OnSubmit(d.SubmitConfig).Body(
		Div().Class("card card-border bg-base-100 w-sm mx-auto").Body(
			Div().Class("card-body gap-3").Body(
				H3().Class("card-title text-lg").Text("Config"),
				Label().Class("w-full").Body(
					Span().Class("label-text").Text("AI backend"),
					// TODO enum
					Select().Class("select").OnChange(valueTo(&d.FormBackend)).Body(
						Range(backends).Slice(d.backendOption),
					),
				),

				// API key
				Div().Body(
					toRef(&inKey, Input()),
					Span().Class("helper-text").Text("API key is required"),
				),

				// OpenAI compatible fields
				If(compat, func() UI {
					return Div().Body(
						toRef(&inURL, Input()),
						Span().Class("helper-text").Text("URL is required"),
					)
				}),
				If(compat, func() UI {
					return Div().Body(
						toRef(&inModel, Input()),
					)
				}),

				Button().Class("btn btn-primary mt-2").Text("Save"),
			),
		),
	)
}

func (d *Dashboard) backendOption(i int) UI {
	b := backends[i]
	opt := Option().Text(b.label).Value(b.value)
	// Selected(false) would render selected="false", which selects the option
	if d.FormBackend == b.value {
		opt.Selected(true)
	}

	return opt
}

func (d *Dashboard) SubmitConfig(_ Context, _ Event) {
	// TODO validate
	args := configArgs(d.FormBackend, d.FormKey, d.FormURL, d.FormModel)
	if args == nil {
		return
	}

	d.model.Mach().Add1(ssA.ConfigUpdate, am.Pass(args))
}

// metric is a single request meter of the dashboard.
type metric struct {
	label string
	value uint64
}

func (d *Dashboard) Metrics() UI {
	rows, ceil := d.requestMetrics()

	// TODO meter connected TUIs
	return Div().Class("mb-5").Body(
		H2().Class("text-xl mb-3").Text("Active Requests"),
		Div().Class("card card-border bg-base-100").Body(
			Div().Class("divide-y divide-base-200").Body(
				Range(rows).Slice(func(i int) UI {
					return metricRow(rows[i], ceil)
				}),
			),
		),
	)
}

// metricRow renders a single request meter.
func metricRow(m metric, ceil uint64) UI {
	width, label := barState(int(m.value), int(ceil))

	return Div().Class("flex items-center gap-3 p-3").Body(
		Div().Class("w-20 text-sm").Text(m.label),
		Div().Class("progress flex-1").Attr("role", "progressbar").Body(
			Div().Class("progress-bar").Style("width", width),
		),
		Span().Class("w-16 text-end text-sm").Text(label),
	)
}

// requestMetrics returns the active request meters and the bar ceiling.
func (d *Dashboard) requestMetrics() (rows []metric, ceil uint64) {
	mach := d.model.Mach()

	reqAI := (mach.Tick(ssA.RequestingAI) - mach.Tick(ssA.RequestedAI)) / 2
	reqTools := (mach.Tick(ssA.RequestingTool) - mach.Tick(ssA.RequestedTool)) / 2
	ceil = max(10, reqAI*2, reqTools*2)

	return []metric{{"AI", reqAI}, {"Tools", reqTools}}, ceil
}

func (d *Dashboard) Splash() UI {
	splash := d.model.Splash()
	if splash == "" {
		return nil
	}

	lines := strings.Split(httpToAnchor(d.model.ConfigBase(), splash), "\n")

	// TODO give names to links
	return Div().Class("mockup-code w-full mb-5").Body(
		Range(lines).Slice(func(i int) UI {
			return Raw("<pre>" + lines[i] + "</pre>")
		}),
	)
}

func (d *Dashboard) Footer() UI {
	cfg := d.model.ConfigBase()

	return Footer().Class(
		"footer footer-center rounded-box bg-base-100 text-base-content p-4").Body(
		Aside().Body(
			P().Body(Raw("<span>" + fixHTMLAnchors(cfg.Agent.Footer) + "</span>")),
		),
	)
}

// validatorClass returns the input class of a required field.
func validatorClass(value string) string {
	if value == "" {
		return "is-invalid"
	}

	return ""
}

// configArgs converts the config form to config update args.
func configArgs(backend, key, url, model string) *shared.AConfigUpdate {
	// TODO validate
	if key == "" {
		return nil
	}

	// TODO enum
	switch backend {

	case "openai":
		cfg := shared.ConfigDefaultAIOpenAI()
		cfg.Key = key
		return &shared.AConfigUpdate{
			ConfigAI: &shared.ConfigAI{
				OpenAI: []shared.ConfigAIOpenAI{cfg},
			},
		}

	case "deepseek":
		return &shared.AConfigUpdate{
			ConfigAI: &shared.ConfigAI{
				OpenAI: []shared.ConfigAIOpenAI{{
					ConfigAICommon: shared.ConfigAICommon{
						Key:   key,
						Model: "deepseek-v4.1-flash",
						URL:   "https://api.deepseek.com/v1",
					},
				}},
			},
		}

	case "gemini":
		cfg := shared.ConfigDefaultAIGemini()
		cfg.Key = key
		return &shared.AConfigUpdate{
			ConfigAI: &shared.ConfigAI{
				Gemini: []shared.ConfigAIGemini{cfg},
			},
		}

	case "openai-compat":
		return &shared.AConfigUpdate{
			ConfigAI: &shared.ConfigAI{
				OpenAI: []shared.ConfigAIOpenAI{{
					ConfigAICommon: shared.ConfigAICommon{
						Key:   key,
						Model: model,
						URL:   url,
					},
				}},
			},
		}
	}

	return nil
}

func httpToAnchor(cfg *shared.Config, html string) string {
	if !AnchorUrls {
		return html
	}

	html = httpToAnchorRe.ReplaceAllString(html, `<a href="$0" class="text-info hover:underline" target="_blank">$0</a>`)
	html = strings.ReplaceAll(html, cfg.Web.DashURL()+"</a>", "Dashboard</a>")
	html = strings.ReplaceAll(html, cfg.Web.AgentURL()+"</a>", "Agent UI</a>")

	return html
}

// TODO css
func fixHTMLAnchors(html string) string {
	return addAnchorClassRe.ReplaceAllString(html, `<a class="text-info hover:underline"`)
}
