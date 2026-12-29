package controller

import (
	"strings"
	"testing"
)

func TestAstraHTMLToText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "strips tags scripts and decodes entities",
			in:   `<div class="x"><b>Hello</b>&amp;<span>世界</span><script>alert("x&y")</script><style>.a{color:red}</style></div>`,
			want: "Hello & 世界",
		},
		{
			name: "inline tags become word boundaries",
			in:   `<p>foo<br>bar<span>baz</span></p>`,
			want: "foo bar baz",
		},
		{
			name: "collapses whitespace and templates",
			in:   "  a \n\t b <template><i>hidden</i></template> c  ",
			want: "a b c",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := astraHTMLToText(tc.in); got != tc.want {
				t.Fatalf("astraHTMLToText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAstraExtractSearchResults(t *testing.T) {
	page := `<html><body>
<div class="result-content extra">
  <a href="https://so.toutiao.com/search/jump?url=https%3A%2F%2Fexample.com%2Fpost%3Fa%3D1%26b%3D2">
    <span>Example <em>Title</em></span>
  </a>
  <p>This is the <b>snippet</b> text.</p>
  <script>if(T.stats){}</script>
</div>
<div class="result-content"><a href="/search/jump?url=not-a-url">no</a></div>
<div class="result-content">
  <a href="https://example.org/second">Second result title</a>
  <div>Summary for second.</div>
</div>
</body></html>`
	results := astraExtractSearchResults(page, 5)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2: %#v", len(results), results)
	}
	if got := results[0]["title"]; got != "Example Title" {
		t.Fatalf("title = %#v", got)
	}
	if got := results[0]["url"]; got != "https://example.com/post?a=1&b=2" {
		t.Fatalf("url = %#v", got)
	}
	if got := results[0]["snippet"]; got != "This is the snippet text." {
		t.Fatalf("snippet = %#v", got)
	}
	if got := results[1]["url"]; got != "https://example.org/second" {
		t.Fatalf("second url = %#v", got)
	}
	if got := results[1]["snippet"]; got != "Summary for second." {
		t.Fatalf("second snippet = %#v", got)
	}
}

func TestAstraExtractSearchResultsTruncatesSnippet(t *testing.T) {
	long := strings.Repeat("字", 260)
	page := `<div class="result-content"><a href="https://example.com/x">有效标题</a><p>` + long + `</p></div>`
	results := astraExtractSearchResults(page, 1)
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	snippet, _ := results[0]["snippet"].(string)
	if !strings.HasSuffix(snippet, "…") || len([]rune(snippet)) != 201 {
		t.Fatalf("snippet rune len = %d, suffix=%q", len([]rune(snippet)), snippet[len(snippet)-3:])
	}
}
