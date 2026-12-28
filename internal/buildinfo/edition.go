package buildinfo

// The editions of the program (docs/decisions/0007).
const (
	Full = "full"
	Slim = "slim"
)

// Edition is which of them this program is. The program sets it as it starts.
var Edition = Full

// ByEdition picks what this program says where the full edition's words would name a
// command that the slim one lacks.
func ByEdition(full, slim string) string {
	if Edition == Slim {
		return slim
	}

	return full
}
