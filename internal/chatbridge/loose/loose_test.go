package loose_test

import (
	"encoding/json"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
)

func TestWhatIsNoObjectIsRefused(t *testing.T) {
	t.Parallel()

	for _, text := range []string{"", "{", "null", "[]", `"a"`, "7"} {
		if object, ok := loose.Parse([]byte(text)); ok {
			t.Errorf("%q is %v", text, object)
		}
	}
}

func TestAMemberOfAnotherTypeIsMissing(t *testing.T) {
	t.Parallel()

	object, ok := loose.Parse([]byte(`{
		"text":"a","empty":"","number":12345678901234567890,"half":1.5,"round":2e3,"flag":true,"none":null,
		"object":{"a":"b"},"rows":[{"a":1},null,"x",{"a":2}]
	}`))
	if !ok {
		t.Fatal("not read")
	}

	for name, wanted := range map[string]bool{"text": true, "empty": false, "number": false, "none": false, "gone": false} {
		if got := object.Text(name) != nil; got != wanted {
			t.Errorf("%s has a text: %v", name, got)
		}
	}

	for name, want := range map[string]int64{"round": 2000, "half": 0, "text": 0, "gone": 0} {
		if got := loose.Value(object.Whole(name)); got != want {
			t.Errorf("%s is %d, want %d", name, got, want)
		}
	}

	if object.Object("object").Text("a") == nil || object.Object("rows") != nil || object.Object("gone").Text("a") != nil {
		t.Error("an object is not read as it is")
	}

	if got := object.Rows("text", "rows"); len(got) != 2 || object.Rows("object", "none") != nil {
		t.Errorf("rows are %v", got)
	}

	if text, err := json.Marshal(object["number"]); err != nil || string(text) != "12345678901234567890" {
		t.Errorf("a number goes back as %s, %v", text, err)
	}
}

func TestValuesAreRead(t *testing.T) {
	t.Parallel()

	for said, want := range map[any]bool{nil: false, false: false, true: true, "": false, "no": true, json.Number("0"): false, json.Number("1"): true} {
		if loose.IsTrue(said) != want {
			t.Errorf("%v is not %v", said, want)
		}
	}

	for said, want := range map[any]string{nil: "other", "": "", json.Number("7"): "7", true: "true"} {
		if got := loose.Spelled(said, "other"); got != want {
			t.Errorf("%v is spelled %q, want %q", said, got, want)
		}
	}

	for said, want := range map[any]string{
		json.Number("1796600000"): "2026-12-06T23:33:20.000Z", json.Number("1796600000000"): "2026-12-06T23:33:20.000Z", "as it is": "as it is", true: "",
	} {
		if got := loose.Value(loose.MomentOf(said)); got != want {
			t.Errorf("%v is the moment %q, want %q", said, got, want)
		}
	}

	parts := []any{map[string]any{"type": "text", "text": "a"}, map[string]any{"type": "image", "text": "b"}, nil, map[string]any{"type": "text", "text": "c"}}
	if got := loose.TextOf(parts); got != "ac" || loose.TextOf("whole") != "whole" || loose.TextOf(7) != "" {
		t.Errorf("the parts are %q", got)
	}
}
