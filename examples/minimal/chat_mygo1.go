//go:build mygo1

package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/desktop/shell"
)

func chat(send func(string) (string, error)) shell.View {
	return func(*ui.Context) {
		input, output := ui.NewSignal(""), ui.NewSignal("")
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Gap(12)).Children(func() {
			ui.TextInput(input).Label("Message").Style(style.Width(style.Fill))
			ui.PrimaryButton("Send").Disabled(func() bool { return input.Get() == "" }).OnClick(func() {
				reply, err := send(input.Peek())
				if err != nil {
					output.Set(err.Error())
					return
				}
				output.Set(reply)
				input.Set("")
			})
			ui.Text(output).Style(style.FontSize(14))
		})
	}
}
