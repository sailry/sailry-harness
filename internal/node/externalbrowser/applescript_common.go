package externalbrowser

import (
	"encoding/json"
	"fmt"
	"strings"
)

// wrapAppleScriptJS builds a self-invoking JavaScript expression that runs
// fnExpr(argJSON) and returns a JSON envelope {ok, value, error} so osascript
// always returns a structured string payload.
func wrapAppleScriptJS(fnExpr string, arg any) (string, error) {
	encoded, err := json.Marshal(arg)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		`(function(){try{const __r=(%s)(%s);return JSON.stringify({ok:true,value:__r===undefined?null:__r});}catch(__e){return JSON.stringify({ok:false,error:String(__e&&__e.message?__e.message:__e)});}})()`,
		fnExpr,
		string(encoded),
	), nil
}

// decodeAppleScriptJS parses the JSON envelope returned by wrapAppleScriptJS.
func decodeAppleScriptJS(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, unavailable("browser JavaScript returned empty result")
	}
	var env struct {
		OK    bool   `json:"ok"`
		Value any    `json:"value"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return nil, unavailable("browser JavaScript returned malformed result: " + err.Error())
	}
	if !env.OK {
		msg := strings.TrimSpace(env.Error)
		if msg == "" {
			msg = "browser JavaScript error"
		}
		return nil, unavailable(msg)
	}
	return env.Value, nil
}
