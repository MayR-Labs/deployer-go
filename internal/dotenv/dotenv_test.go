package dotenv

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := "\ufeff# comment\n\nexport A=1\nB = two words # trailing\r\nC=\"line\\nnext \\\"q\\\" \\$HOME\"\n" +
		"D='single $x # not a comment'\nE=\nF=\"multi\nline\" # ok\nG=`tick`\nA=3\nH=a#b\n"
	got, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Var{
		{Key: "A", Value: "3"},
		{Key: "B", Value: "two words"},
		{Key: "C", Value: "line\nnext \"q\" $HOME"},
		{Key: "D", Value: "single $x # not a comment"},
		{Key: "E", Value: ""},
		{Key: "F", Value: "multi\nline"},
		{Key: "G", Value: "tick"},
		{Key: "H", Value: "a#b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"NOEQUALS\n", "1BAD=x\n", "A=\"open\n", "A=\"x\" junk\n"} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%q: expected an error", in)
		}
	}
	_, err := Parse([]byte("A=1\n\nB=\"x\" junk\n"))
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("want a line 3 error, got %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	vars := []Var{
		{Key: "PLAIN", Value: "abc-123_./:@"},
		{Key: "SPACE", Value: "hello world"},
		{Key: "DOLLAR", Value: "p@$$word"},
		{Key: "QUOTES", Value: `it's "quoted"`},
		{Key: "NL", Value: "a\nb\\c $X"},
		{Key: "HASH", Value: "a #b"},
		{Key: "EMPTY", Value: ""},
	}
	out := Format([]string{"header", ""}, append(vars, Var{Key: "SECRET", Missing: true, Note: "can't be read"}))
	if !strings.HasPrefix(string(out), "# header\n#\n\n") || !strings.Contains(string(out), "# SECRET=  # can't be read\n") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	got, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, vars) {
		t.Fatalf("round trip:\n got %#v\nwant %#v\n%s", got, vars, out)
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"abc":   "abc",
		"a b":   "'a b'",
		"a'b":   `"a'b"`,
		"a\nb":  `"a\nb"`,
		"$HOME": "'$HOME'",
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}
