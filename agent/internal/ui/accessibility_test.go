package ui

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/assets"
)

type parsedInput struct {
	ID   string
	Type string
}

func TestEveryInputHasALabel(t *testing.T) {
	for name, page := range accessibilityPages(t) {
		assertInputsLabelled(t, name, page)
	}
}

func TestAccessibilityBaseline(t *testing.T) {
	pages := accessibilityPages(t)
	welcome, ok := pages["welcome"]
	if !ok {
		t.Fatal("welcome page was not rendered")
	}
	assertContains(t, welcome, `class="skip-link"`, `href="#main"`, `id="main"`)

	css, err := assets.UI.ReadFile("ui/static/bittern.css")
	if err != nil {
		t.Fatal(err)
	}
	stylesheet := string(css)
	assertContains(t, stylesheet, ":focus-visible", "outline:", "prefers-reduced-motion")

	for name, page := range pages {
		if strings.Contains(page, `tabindex="1"`) {
			t.Errorf("%s has a positive tabindex", name)
		}
	}
}

func TestPaletteMeetsWCAGAA(t *testing.T) {
	css, err := assets.UI.ReadFile("ui/static/bittern.css")
	if err != nil {
		t.Fatal(err)
	}
	colorPattern := regexp.MustCompile(`--color-([a-z0-9-]+):\s*(#[0-9a-fA-F]{6});`)
	colors := make(map[string]string)
	for _, match := range colorPattern.FindAllStringSubmatch(string(css), -1) {
		colors[match[1]] = match[2]
	}
	if len(colors) == 0 {
		t.Fatal("no palette colors found in stylesheet")
	}

	pairs := []struct {
		foreground string
		background string
		minimum    float64
	}{
		{"text", "background", 4.5},
		{"muted", "background", 4.5},
		{"link", "background", 4.5},
		{"text", "surface", 4.5},
		{"muted", "surface", 4.5},
		{"link", "surface", 4.5},
		{"on-primary", "primary", 4.5},
		{"on-primary", "primary-hover", 4.5},
		{"ok-text", "ok-background", 4.5},
		{"degraded-text", "degraded-background", 4.5},
		{"failed-text", "failed-background", 4.5},
		{"unknown-text", "unknown-background", 4.5},
		{"info-text", "info-background", 4.5},
		{"focus", "background", 3.0},
		{"focus", "surface", 3.0},
	}
	for _, pair := range pairs {
		foreground, foregroundOK := colors[pair.foreground]
		background, backgroundOK := colors[pair.background]
		if !foregroundOK || !backgroundOK {
			t.Errorf("palette is missing %s or %s", pair.foreground, pair.background)
			continue
		}
		ratio := contrastRatio(foreground, background)
		if ratio < pair.minimum {
			t.Errorf("%s on %s contrast %.2f is below %.2f", pair.foreground, pair.background, ratio, pair.minimum)
		}
	}
}

func accessibilityPages(t *testing.T) map[string]string {
	t.Helper()
	applier := &fakeApplier{}
	server, client := newTestServer(t, Options{Applier: applier, MockPreview: true})
	pages := make(map[string]string)
	for name, path := range map[string]string{
		"welcome": "/ui/wizard",
		"network": "/ui/wizard/network",
		"storage": "/ui/wizard/storage",
		"camera":  "/ui/wizard/camera",
		"cameras": "/ui/cameras",
		"status":  "/ui/status",
		"error":   "/ui/missing",
	} {
		_, pages[name] = getPage(t, client, server.URL+path)
	}
	pages["review"] = completeToReview(t, client, server.URL)
	_, pages["done"] = postPage(t, client, server.URL+"/ui/wizard/apply", url.Values{})
	_, pages["camera-error"] = postPage(t, client, server.URL+"/ui/wizard/camera", url.Values{
		"name":      {""},
		"address":   {"not-an-address"},
		"rtsp_port": {"70000"},
		"rtsp_path": {"stream1"},
	})
	for _, state := range []string{"booting", "ready", "degraded", "updating", "failed"} {
		_, pages["status-"+state] = getPage(t, client,
			fmt.Sprintf("%s/ui/status?state=%s", server.URL, state))
	}
	return pages
}

func assertInputsLabelled(t *testing.T, pageName, body string) {
	t.Helper()
	cleaned := body
	if index := strings.Index(strings.ToLower(cleaned), "<!doctype"); index >= 0 {
		if end := strings.Index(cleaned[index:], ">"); end >= 0 {
			cleaned = cleaned[:index] + cleaned[index+end+1:]
		}
	}
	decoder := xml.NewDecoder(strings.NewReader(cleaned))
	labels := make(map[string]bool)
	idCounts := make(map[string]int)
	var inputs []parsedInput
	var fieldsets []bool

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%s: parse rendered HTML: %v", pageName, err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			attributes := make(map[string]string, len(value.Attr))
			for _, attribute := range value.Attr {
				attributes[attribute.Name.Local] = attribute.Value
			}
			if id := attributes["id"]; id != "" {
				idCounts[id]++
			}
			if tabindex := attributes["tabindex"]; tabindex != "" {
				if number, err := strconv.Atoi(tabindex); err == nil && number > 0 {
					t.Errorf("%s: positive tabindex %q", pageName, tabindex)
				}
			}
			switch value.Name.Local {
			case "label":
				if target := attributes["for"]; target != "" {
					labels[target] = true
				}
			case "input":
				inputs = append(inputs, parsedInput{
					ID:   attributes["id"],
					Type: strings.ToLower(attributes["type"]),
				})
			case "fieldset":
				fieldsets = append(fieldsets, false)
			case "legend":
				if len(fieldsets) != 0 {
					fieldsets[len(fieldsets)-1] = true
				}
			}
		case xml.EndElement:
			if value.Name.Local == "fieldset" && len(fieldsets) != 0 {
				hasLegend := fieldsets[len(fieldsets)-1]
				fieldsets = fieldsets[:len(fieldsets)-1]
				if !hasLegend {
					t.Errorf("%s: fieldset has no legend", pageName)
				}
			}
		}
	}

	for _, input := range inputs {
		if input.Type == "hidden" {
			continue
		}
		if input.ID == "" {
			t.Errorf("%s: input has no id", pageName)
			continue
		}
		if !labels[input.ID] {
			t.Errorf("%s: input %q has no label", pageName, input.ID)
		}
	}
	for id, count := range idCounts {
		if count > 1 {
			t.Errorf("%s: id %q is used %d times", pageName, id, count)
		}
	}
}

func contrastRatio(first, second string) float64 {
	firstLuminance := relativeLuminance(first)
	secondLuminance := relativeLuminance(second)
	light := math.Max(firstLuminance, secondLuminance)
	dark := math.Min(firstLuminance, secondLuminance)
	return (light + 0.05) / (dark + 0.05)
}

func relativeLuminance(color string) float64 {
	value := strings.TrimPrefix(color, "#")
	parsed, err := strconv.ParseUint(value, 16, 32)
	if err != nil || len(value) != 6 {
		return 0
	}
	channels := []float64{
		float64((parsed>>16)&0xff) / 255,
		float64((parsed>>8)&0xff) / 255,
		float64(parsed&0xff) / 255,
	}
	for index, channel := range channels {
		if channel <= 0.03928 {
			channels[index] = channel / 12.92
		} else {
			channels[index] = math.Pow((channel+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2]
}
