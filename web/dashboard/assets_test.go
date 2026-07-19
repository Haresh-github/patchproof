package assets_test

import (
	"strings"
	"testing"

	assets "patchproof/web/dashboard"
)

func TestEmbeddedAssetsArePresent(t *testing.T) {
	for _, name := range []string{"index.html", "styles.css", "app.js"} {
		data, err := assets.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("ReadFile(%q) = %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("ReadFile(%q) returned empty content", name)
		}
	}
}

func TestAppJSNeverUsesInnerHTML(t *testing.T) {
	data, err := assets.FS.ReadFile("app.js")
	if err != nil {
		t.Fatalf("ReadFile(app.js) = %v", err)
	}
	if strings.Contains(string(data), "innerHTML") {
		t.Fatal("app.js uses innerHTML; evidence values must be rendered via textContent or equivalent safe DOM operations")
	}
}

func TestIndexHTMLReferencesOnlyLocalAssets(t *testing.T) {
	data, err := assets.FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("ReadFile(index.html) = %v", err)
	}
	html := string(data)
	if strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Fatal("index.html references a remote resource; only local assets are allowed")
	}
	if !strings.Contains(html, `href="/styles.css"`) {
		t.Error("index.html does not reference the local styles.css")
	}
	if !strings.Contains(html, `src="/app.js"`) {
		t.Error("index.html does not reference the local app.js")
	}
}
