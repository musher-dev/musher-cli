package machine

import "testing"

func TestCompletionCmdValidArgs(t *testing.T) {
	cmd := NewCompletion()

	want := map[string]bool{
		"bash":       false,
		"zsh":        false,
		"fish":       false,
		"powershell": false,
	}

	for _, arg := range cmd.ValidArgs {
		if _, ok := want[arg]; ok {
			want[arg] = true
		}
	}

	for name, found := range want {
		if !found {
			t.Errorf("missing valid arg %q", name)
		}
	}
}
