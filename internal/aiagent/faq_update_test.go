package aiagent

import "testing"

func TestParseFAQVerdict(t *testing.T) {
	cases := []struct {
		in, verdict, answer string
	}{
		{`{"verdict":"same","question":"","answer":""}`, "same", ""},
		{"```json\n{\"verdict\": \"UPDATE\", \"question\": \"Q?\", \"answer\": \"New fee is 2%.\"}\n```", "update", "New fee is 2%."},
		{`{"verdict":"different"}`, "different", ""},
		{`{"verdict":"replace"}`, "different", ""},
		{`not json`, "different", ""},
	}
	for _, c := range cases {
		v := parseFAQVerdict(c.in)
		if v.Verdict != c.verdict || v.Answer != c.answer {
			t.Errorf("parseFAQVerdict(%q) = %+v, want verdict %q answer %q", c.in, v, c.verdict, c.answer)
		}
	}
}

func TestSyncedSnippet(t *testing.T) {
	synced := "<p>Body</p>\n<p>Source: <a href=\"https://developers.polkadot.com/wiki/x/#y\">https://developers.polkadot.com/wiki/x/#y</a></p>\n"
	if !syncedSnippet.MatchString(synced) {
		t.Error("docs snippet should count as synced")
	}
	for _, s := range []string{
		"Reinstall the app, then restore from Google Drive.",
		"<p>Source: <a href=\"https://example.com\">x</a></p><p>More text after the link.</p>",
	} {
		if syncedSnippet.MatchString(s) {
			t.Errorf("%q should not count as synced", s)
		}
	}
}
