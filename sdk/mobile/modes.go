package mobile

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/client"
)

// ModeChoices and ChooseMode use the same mode policy as the bridge, including
// clearing a selected plugin's option when returning to a built-in mode.
func ModeChoices(config Object, modes []Object) (selected string, choices []string, err error) {
	cfg, decl, err := modeData(config, modes)
	if err != nil {
		return "", nil, err
	}
	view, err := client.ProjectModesJSON(cfg, decl)
	if err != nil {
		return "", nil, err
	}
	var value client.ModesView
	if err = json.Unmarshal(view, &value); err != nil {
		return "", nil, err
	}
	if value.Selected != nil {
		selected = *value.Selected
	}
	return selected, value.Choices, nil
}

func ChooseMode(config Object, modes []Object, key string) (Object, error) {
	cfg, decl, err := modeData(config, modes)
	if err != nil {
		return nil, err
	}
	updated, err := client.SelectModeJSON(cfg, decl, key)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, errors.New("mode unavailable")
	}
	var out Object
	dec := json.NewDecoder(bytes.NewReader(updated))
	dec.UseNumber()
	if err = dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func modeData(config Object, modes []Object) ([]byte, []byte, error) {
	cfg, err := json.Marshal(config)
	if err != nil {
		return nil, nil, err
	}
	if modes == nil {
		modes = []Object{}
	}
	decl, err := json.Marshal(modes)
	return cfg, decl, err
}
