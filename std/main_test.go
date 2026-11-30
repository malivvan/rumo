package main

import (
	"strings"
	"testing"
)

func TestSourceStringLiteral(t *testing.T) {
	if got := sourceStringLiteral("abc"); got != "`abc`" {
		t.Fatalf("plain = %q", got)
	}
	got := sourceStringLiteral("a`b")
	if !strings.Contains(got, "\"`\"") || !strings.Contains(got, "`a`") {
		t.Fatalf("backtick = %q", got)
	}
}

func TestExtractReturnType(t *testing.T) {
	cases := map[string]string{
		"":         "",
		"s string": "string",
		"time":     "time",
		"r float":  "float",
	}
	for in, want := range cases {
		if got := extractReturnType(in); got != want {
			t.Fatalf("extractReturnType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseFuncDef(t *testing.T) {
	doc := parseFuncDef("add(a int, b int) (c int) adds two numbers")
	if doc.kind != kindFunc || doc.name != "add" {
		t.Fatalf("name/kind = %q/%v", doc.name, doc.kind)
	}
	if doc.params != "a int, b int" {
		t.Fatalf("params = %q", doc.params)
	}
	if doc.ret != "int" {
		t.Fatalf("ret = %q", doc.ret)
	}
	if doc.comment != "adds two numbers" {
		t.Fatalf("comment = %q", doc.comment)
	}

	// A malformed definition falls back to the raw text as the name.
	if got := parseFuncDef("weird"); got.name != "weird" {
		t.Fatalf("malformed name = %q", got.name)
	}
}

func TestParseConstDef(t *testing.T) {
	doc := parseConstDef("answer int the answer")
	if doc.kind != kindConst || doc.name != "answer" {
		t.Fatalf("name/kind = %q/%v", doc.name, doc.kind)
	}
	if doc.comment != "the answer" {
		t.Fatalf("comment = %q", doc.comment)
	}
	if got := parseConstDef("odd"); got.name != "odd" {
		t.Fatalf("malformed name = %q", got.name)
	}
}

func TestGenerateModuleDoc(t *testing.T) {
	docs := []exportDoc{
		{kind: kindConst, name: "answer", comment: "the answer"},
		{kind: kindConst, name: "bare"},
		{kind: kindFunc, name: "add", params: "a int", ret: "int", comment: "adds"},
		{kind: kindFunc, name: "noop", params: ""},
	}
	out := generateModuleDoc("demo", docs)
	for _, want := range []string{
		"title: Standard Library - demo",
		`demo := import("demo")`,
		"## Constants",
		"- `answer`: the answer",
		"- `bare`",
		"## Functions",
		"- `add(a int) => int`: adds",
		"- `noop()`",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("generated doc missing %q:\n%s", want, out)
		}
	}

	empty := generateModuleDoc("empty", nil)
	if strings.Contains(empty, "## Constants") || strings.Contains(empty, "## Functions") {
		t.Fatalf("empty module should not list sections:\n%s", empty)
	}
}

func TestExtractModuleDocs(t *testing.T) {
	t.Chdir("..") // the generator scans ./std/<module>/
	docs := extractModuleDocs("fmt")
	if len(docs) == 0 {
		t.Fatal("extractModuleDocs(fmt) found nothing")
	}
	var names []string
	for _, d := range docs {
		names = append(names, d.name)
	}
	joined := strings.Join(names, ",")
	for _, want := range []string{"sprintf", "print", "println"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("fmt docs missing %q: %v", want, names)
		}
	}
	// Unknown module: no files, no docs.
	if got := extractModuleDocs("does-not-exist"); len(got) != 0 {
		t.Fatalf("unknown module returned %d docs", len(got))
	}
}
