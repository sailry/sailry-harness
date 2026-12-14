// Example minimal runs an offline, in-memory model in a native Shell.
// No default profile, credentials, tools or prompts are installed.
package main

import (
	"context"
	"log"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/shell"
	"github.com/sailry/sailry-harness/sdk/kernel"
	"github.com/sailry/sailry-harness/sdk/runtime"
	"github.com/sailry/sailry-harness/sdk/runtime/loop"
)

func modules() []kernel.Module {
	return []kernel.Module{
		{ID: "echo", Register: func(s *kernel.Scope) error {
			return kernel.Provide[loop.Model](s, "echo", func(_ context.Context, in loop.Input, write func(string) error) (*loop.Call, error) {
				return nil, write(in.Messages[len(in.Messages)-1].Text)
			})
		}},
		loop.Module("local", loop.Options{DefaultModel: "echo"}),
		{ID: "chat", Requires: []string{"local"}, Register: registerChat},
	}
}

func registerChat(s *kernel.Scope) error {
	var input, output string
	return kernel.Provide[shell.View](s, "chat", func(c *ui.Context) {
		agent, _ := runtime.Lookup(s.Kit(), "local")
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			ui.TextInput(c, &input).FillWidth().Label("Message")
			if ui.PrimaryButton(c, "Send").Disabled(input == "").Clicked() {
				output = ""
				// Only the synchronous echo fixture runs on the UI thread. Run a
				// network provider on a worker and publish its events on the UI thread.
				err := agent.Run(s.Context(), runtime.Request{SessionID: "demo", Text: input}, func(e runtime.Event) error {
					if e.Kind == runtime.Text {
						output += e.Text
					}
					return nil
				})
				if err != nil {
					output = err.Error()
				} else {
					input = ""
				}
			}
			ui.Text(c, output).FontSize(14)
		})
	})
}
func main() {
	if err := shell.Run(shell.Options{Title: "Local echo", Root: "chat", Modules: modules()}); err != nil {
		log.Fatal(err)
	}
}
