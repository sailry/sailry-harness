package tabbridge

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func register(browser, path string) error {
	root := `Software\Google\Chrome`
	if browser == "edge" {
		root = `Software\Microsoft\Edge`
	}
	key, existing, err := registry.CreateKey(registry.CURRENT_USER, root+`\NativeMessagingHosts\com.sailry.tab`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if existing {
		value, _, err := key.GetStringValue("")
		if err == nil && strings.EqualFold(value, path) {
			return nil
		}
		if !errors.Is(err, registry.ErrNotExist) {
			return errors.New("a different Sailry native host is already registered")
		}
	}
	return key.SetStringValue("", path)
}
