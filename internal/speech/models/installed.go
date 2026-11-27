package models

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// InstalledPaths opens a verified installed model without initializing the
// controller's download manager or sweeping its staging directory. This is used
// for batch recognition on the machine hosting the profile.
func InstalledPaths(directory string, id *protocol.ModelID) (string, string, error) {
	manager := Manager{options: Options{Directory: directory}}
	var definition *protocol.ModelsDefinition
	if id != nil {
		data, err := os.ReadFile(filepath.Join(directory, "models", "speech.json"))
		if err != nil {
			return "", "", err
		}
		var records []Record
		if err = json.Unmarshal(data, &records); err != nil {
			return "", "", err
		}
		for _, record := range records {
			if record.ID == *id && record.Installed && record.Definition.Format.Kind == "sense_voice" && localmodels.ValidateDefinition(&record.Definition) == nil {
				definition = &record.Definition
				break
			}
		}
		if definition == nil {
			return "", "", ErrMissing
		}
	}
	capture := Capture{directory: manager.path(id), definition: definition}
	if !capture.Ready() {
		return "", "", ErrMissing
	}
	graph, tokens := capture.Paths()
	return graph, tokens, nil
}
