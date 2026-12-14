package render

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testBrowser(t *testing.T) string {
	t.Helper()
	if os.Getenv("MU_CHROMIUM") == "" {
		t.Skip("build the web client and set MU_CHROMIUM for the isolated browser tests")
	}
	b, err := Browser(false)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestIsolatedHTML(t *testing.T) {
	b := testBrowser(t)
	var requests atomic.Int32
	listener := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer listener.Close()
	const safe = `<div style="height:80px;width:450px;background:#347988">Visible</div>`
	extra := strings.ReplaceAll(`<script>document.body.remove();fetch('CANARY')</script>
 <img src="CANARY" onerror="document.body.remove()"><iframe src="CANARY"></iframe>
 <link rel="stylesheet" href="CANARY"><meta http-equiv="refresh" content="0; url=CANARY">
 <style>@import url(CANARY);body{background-image:url(CANARY)}</style>
 <object data="file:///not-a-note"></object><svg onload="fetch('CANARY')"></svg>`, "CANARY", listener.URL)
	preview := func(html string) Image {
		t.Helper()
		o, err := Run(t.Context(), b, Input{HTML: html, Width: 330, Height: 96})
		if err != nil {
			t.Fatal(err)
		}
		if len(o.Images) != 1 {
			t.Fatal("expected one PNG")
		}
		return o.Images[0]
	}
	got := preview(extra + safe)
	if requests.Load() != 0 || !got.OverflowX || got.OverflowY || got.ContentWidth != 450 || !bytes.Equal(got.Data, preview(safe).Data) {
		t.Fatal("unexpected request, layout or pixels")
	}
}

func TestRenderLimits(t *testing.T) {
	b := testBrowser(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := Run(ctx, b, Input{HTML: "test", Width: 330, Height: 96}); err == nil {
		t.Fatal("ignored deadline")
	}
	for _, tc := range []struct {
		input Input
		want  string
	}{
		{Input{HTML: "<script>bad()</script>"}, "No visible pixels"},
		{Input{HTML: "<div style='height:1800px'>long</div>"}, "Layout too large"},
		{Input{DocumentMode: true, Markdown: strings.Repeat("```mu-html\nok\n```\n\n", 9)}, "up to 8"},
	} {
		tc.input.Width = 330
		tc.input.Height = 96
		if _, err := Run(t.Context(), b, tc.input); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %s, got %v", tc.want, err)
		}
	}
}
