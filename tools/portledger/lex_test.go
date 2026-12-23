package main

import "testing"

func TestLexRust(t *testing.T) {
	src := "/* a /* b */ c */ fn a<'x>(c: char) { let q = '\"'; let b = b'{'; let s = r####\"}\"#}\"####; let s = r#\"}\"}\"#; '\\'' ; '}' ; 'é' ; \"\\\"}\" } // }\nr#type 1..2"
	toks := lexRust(src)
	if err := balanced(toks); err != nil {
		t.Fatal(err)
	}
	last := toks[len(toks)-4]
	if last.text != "type" || last.line != 2 {
		t.Fatalf("got %+v", last)
	}
}
