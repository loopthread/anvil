package instance

import (
	"strings"
	"testing"
)

func TestParsePropertiesRoundTrip(t *testing.T) {
	input := "# server settings\r\n" +
		"motd=Hello world\r\n" +
		"\r\n" +
		"difficulty:hard\r\n" +
		"duplicate=one\r\n" +
		"duplicate=two\r\n" +
		"odd = value with spaces \r\n" +
		"# trailing comment\r\n"
	doc := ParseProperties([]byte(input))
	if got := string(doc.Bytes()); got != input {
		t.Errorf("round trip changed the file:\n got: %q\nwant: %q", got, input)
	}
	if doc.LineEnding != "\r\n" {
		t.Errorf("LineEnding = %q, want CRLF", doc.LineEnding)
	}
}

func TestParsePropertiesNoTrailingNewline(t *testing.T) {
	doc := ParseProperties([]byte("a=1\nb=2"))
	if got := string(doc.Bytes()); got != "a=1\nb=2\n" {
		t.Errorf("Bytes() = %q", got)
	}
}

func TestParsePropertiesSplitting(t *testing.T) {
	cases := []struct {
		line, key, value string
	}{
		{"a=b", "a", "b"},
		{"a:b", "a", "b"},
		{"a b", "a", "b"},
		{"a = b", "a", "b"},
		{"a=", "a", ""},
		{"=b", "", "b"},
		{"a", "a", ""},
		{`a\=b=c`, `a\=b`, "c"},
	}
	for _, c := range cases {
		key, value := splitPropertyLine(c.line)
		if key != c.key || value != c.value {
			t.Errorf("splitPropertyLine(%q) = (%q, %q), want (%q, %q)", c.line, key, value, c.key, c.value)
		}
	}
}

func TestPropertiesGetSetRemove(t *testing.T) {
	doc := ParseProperties([]byte("a=1\nb=2\na=3\n"))
	if v, ok := doc.Get("a"); !ok || v != "3" {
		t.Errorf("Get(a) = %q, %v; want 3, true", v, ok)
	}
	doc.Set("a", "4")
	if v, _ := doc.Get("a"); v != "4" {
		t.Errorf("after Set, Get(a) = %q", v)
	}
	if strings.Count(string(doc.Bytes()), "a=4") != 2 {
		t.Errorf("Set should update every duplicate:\n%s", doc.Bytes())
	}
	doc.Set("c", "5")
	if v, ok := doc.Get("c"); !ok || v != "5" {
		t.Errorf("Set did not append c")
	}
	doc.Remove("a")
	if _, ok := doc.Get("a"); ok {
		t.Errorf("Remove left a behind")
	}
}

func TestPropertiesMerge(t *testing.T) {
	doc := ParseProperties([]byte("# keep\nlevel-name=world\nmotd=old\nmotd=older\n"))
	doc.Merge([][2]string{{"motd", "New"}, {"server-port", "25565"}})
	out := string(doc.Bytes())
	if strings.Count(out, "motd=New") != 2 || strings.Contains(out, "motd=old") {
		t.Errorf("motd not merged:\n%s", out)
	}
	if !strings.Contains(out, "server-port=25565") || !strings.Contains(out, "level-name=world") || !strings.Contains(out, "# keep") {
		t.Errorf("merge lost content:\n%s", out)
	}
}

func TestPropertiesValidate(t *testing.T) {
	doc := ParseProperties([]byte("ok=1\n"))
	if err := doc.Validate(); err != nil {
		t.Errorf("valid doc rejected: %v", err)
	}
	bad := PropertiesDoc{Lines: []PropertyLine{{Kind: PropertyEntry, Key: "bad key", Value: "x"}}}
	if err := bad.Validate(); err == nil {
		t.Errorf("key with a space should be rejected")
	}
	empty := PropertiesDoc{Lines: []PropertyLine{{Kind: PropertyEntry, Key: "", Value: "x"}}}
	if err := empty.Validate(); err == nil {
		t.Errorf("empty key should be rejected")
	}
}

func TestPropertiesEscapesNewlines(t *testing.T) {
	doc := PropertiesDoc{Lines: []PropertyLine{{Kind: PropertyEntry, Key: "motd", Value: "one\ntwo"}}}
	if got := string(doc.Bytes()); got != "motd=one\\ntwo\n" {
		t.Errorf("Bytes() = %q", got)
	}
}
