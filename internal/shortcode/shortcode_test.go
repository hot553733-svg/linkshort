package shortcode

import "testing"

func TestGenerate(t *testing.T) {
	code, err := Generate(8)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 8 {
		t.Fatalf("expected length 8, got %d", len(code))
	}
	other, _ := Generate(8)
	if code == other {
		t.Fatal("two generated codes should differ")
	}
}
