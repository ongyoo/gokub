package generator

import "testing"

func TestBoolFieldNotRequired(t *testing.T) {
	fields, err := parseFields("active:bool,name:string")
	if err != nil {
		t.Fatal(err)
	}
	if fields[0].Validate != "" {
		t.Errorf("bool should not be required, got validate %q", fields[0].Validate)
	}
	if fields[1].Validate != "required" {
		t.Errorf("string should stay required, got %q", fields[1].Validate)
	}
}

func TestOneofSampleUsesFirstOption(t *testing.T) {
	fields, _ := parseFields("status:string:oneof=paid pending")
	got := sampleJSONValue(fields[0])
	if got != `"paid"` {
		t.Errorf("oneof sample = %s, want \"paid\"", got)
	}
}
