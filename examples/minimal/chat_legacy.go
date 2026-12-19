//go:build !mygo1

package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/shell"
)

func chat(send func(string) (string, error)) shell.View {
	var input, output string
	return func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			ui.TextInput(c, &input).FillWidth().Label("Message")
			if ui.PrimaryButton(c, "Send").Disabled(input == "").Clicked() {
				var err error
				output, err = send(input)
				if err != nil {
					output = err.Error()
				} else {
					input = ""
				}
			}
			ui.Text(c, output).FontSize(14)
		})
	}
}
