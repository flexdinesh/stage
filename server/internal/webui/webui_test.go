package webui

import "testing"

func TestNamed(t *testing.T) {
	index := []byte(`<head>
    <meta name="apple-mobile-web-app-title" content="Stage" />
    <title>Stage</title>
</head>`)
	got := string(Named(index, `Stage · <work> & "co"`))
	want := `<head>
    <meta name="apple-mobile-web-app-title" content="Stage · &lt;work&gt; &amp; &#34;co&#34;" />
    <title>Stage · &lt;work&gt; &amp; &#34;co&#34;</title>
</head>`
	if got != want {
		t.Fatalf("Named:\n%s\nwant:\n%s", got, want)
	}
	if string(Named(index, "Stage")) != string(index) {
		t.Fatal("the plain name changed the page")
	}
}
