package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"chromatrope/brain/internal/config"
)

// Every stylesheet and script the two documents ask for has to exist.
//
// This is here because splitting the console out of index.html moved four files around and added a
// fifth, and the failure mode of getting that wrong is a television that loads a page, finds no
// player, and shows black — with a 404 in a log nobody is reading. A broken reference should fail
// the build instead.
func TestEveryReferencedAssetIsServed(t *testing.T) {
	srv := httptest.NewServer(assets())
	defer srv.Close()

	ref := regexp.MustCompile(`(?:src|href)="(/[^"]+)"`)
	for _, doc := range []string{"/index.html", "/frame.html"} {
		body := get(t, srv.URL+doc, http.StatusOK)
		found := ref.FindAllStringSubmatch(body, -1)
		if len(found) == 0 {
			t.Fatalf("%s references no assets at all — did the document stop loading its scripts?", doc)
		}
		for _, m := range found {
			get(t, srv.URL+m[1], http.StatusOK)
		}
	}
}

// The player must not depend on the console. /frame exists so a television never loads the admin
// interface, and a single stray reference would undo that quietly — the page would still work,
// which is exactly why nobody would notice.
func TestTheFrameNeverReachesTheConsole(t *testing.T) {
	srv := httptest.NewServer(assets())
	defer srv.Close()

	// A reference is a thing that loads a file — a quoted path, a url(), an attribute. Prose is
	// not: player.js says in its own header that it knows nothing about the console, and a check
	// that failed on that would be a check nobody could write comments around.
	for _, doc := range []string{"/frame.html", "/player.js", "/player.css", "/common.js"} {
		body := get(t, srv.URL+doc, http.StatusOK)
		for _, forbidden := range []string{"console.js", "console.css"} {
			name := regexp.QuoteMeta(forbidden)
			loads := regexp.MustCompile(strings.Join([]string{
				`(?:src|href)="[^"]*` + name,   // an HTML attribute
				`url\(\s*['"]?[^)'"]*` + name,  // a CSS url()
				`@import[^;]*` + name,          // a CSS import
				`['"][^'"\s]*` + name + `['"]`, // a path in a quoted string
			}, "|"))
			if loads.MatchString(body) {
				t.Errorf("%s loads %s: the player has learned about the console", doc, forbidden)
			}
		}
	}
}

// The console warns that the native renderer will not draw certain widgets. That warning is only
// worth anything if it names the same types the brain actually leaves out, and the two are written
// in different languages a thousand lines apart — so read the console's list back and compare it.
func TestTheConsoleAgreesWithTheBrainAboutWhatNativeOmits(t *testing.T) {
	srv := httptest.NewServer(assets())
	defer srv.Close()

	body := get(t, srv.URL+"/console.js", http.StatusOK)
	decl := regexp.MustCompile(`ENGINE_OMITS\s*=\s*\{([^}]*)\}`).FindStringSubmatch(body)
	if decl == nil {
		t.Fatal("the console no longer declares ENGINE_OMITS — has the warning been dropped?")
	}

	for _, engine := range config.Engines {
		listed := regexp.MustCompile(engine + `\s*:\s*\[([^\]]*)\]`).FindStringSubmatch(decl[1])
		if listed == nil {
			t.Errorf("the console says nothing about the %q engine", engine)
			continue
		}
		got := []string{}
		for _, name := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(listed[1], -1) {
			got = append(got, name[1])
		}
		if want := config.EngineOmits(engine); !slices.Equal(got, want) {
			t.Errorf("%s: the console omits %v, the brain omits %v", engine, got, want)
		}
	}
}

// A deployed renderer reaches a television because the hash changed, so the hash has to notice.
func TestRendererVersionIsStableAndShort(t *testing.T) {
	first := rendererVersion()
	if len(first) != 12 {
		t.Fatalf("version should be a short hash, got %q", first)
	}
	if second := rendererVersion(); second != first {
		t.Errorf("version changed between calls: %q then %q", first, second)
	}
}

// Embedded files carry no modification time, so a response with no validator is one a browser may
// cache on a guess — and a television that guesses wrong runs last week's player until somebody
// power-cycles it.
func TestAssetsCarryAValidator(t *testing.T) {
	srv := httptest.NewServer(assets())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/player.js")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := res.Header.Get("ETag"); got != `"`+rendererVersion()+`"` {
		t.Errorf("ETag should be the renderer version, got %q", got)
	}
	if got := res.Header.Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Errorf("Cache-Control should force revalidation, got %q", got)
	}
}

func get(t *testing.T, url string, want int) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("GET %s: status %d, want %d", url, res.StatusCode, want)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return string(body)
}
