package webui

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/appicon"
)

func TestHomeScreenIdentity(t *testing.T) {
	index := []byte(`<head>
    <meta name="apple-mobile-web-app-title" content="Stage" />
    <link rel="manifest" href="/manifest.webmanifest" />
    <link rel="apple-touch-icon" href="/icons/apple-touch-icon.png" />
    <title>Stage</title>
</head>`)
	icon := appicon.Resolve(appicon.Settings{Style: appicon.StyleTile, Color: "teal"}, "", false)
	icon.Suffix = `<work> & "co"`
	got := string(withIdentity(index, icon))
	want := `<head>
    <meta name="apple-mobile-web-app-title" content="Stage · &lt;work&gt; &amp; &#34;co&#34;" />
    <link rel="manifest" href="/manifest.webmanifest" />
    <link rel="apple-touch-icon" href="/icons/apple-touch-icon.png?v=` + icon.Version() + `" />
    <title>Stage · &lt;work&gt; &amp; &#34;co&#34;</title>
</head>`
	if got != want {
		t.Fatalf("withIdentity:\n%s\nwant:\n%s", got, want)
	}
}
