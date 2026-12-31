package install

import (
	"encoding/json"
	"os"
)

// ResultEnv names a file install and update write their Result to, whatever
// they print. A worker update reads the reason of a failure and its fix
// there, also from the release's own CLI and install-dev.sh.
const ResultEnv = "STAGE_INSTALL_RESULT"

// WriteResult writes r to path.
func WriteResult(path string, r *Result) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// ReadResult is the failed Result in path (nil: none written, or it
// succeeded).
func ReadResult(path string) *Result {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var r Result
	if json.Unmarshal(data, &r) != nil || r.OK || r.Message == "" {
		return nil
	}
	return &r
}
