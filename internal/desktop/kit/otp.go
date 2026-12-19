// InputOTP is adapted from Lobe MyGo's field.InputOTP
// (github.com/lobehub/lobe-mygo pkg/field/otp.go at 5b3ecde, with the
// bits of fieldRow and styleField from pkg/field/input.go it uses):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: the cells take a text input's look from MyGo's theme (the
// Surface, the input border, the radius, the focus color on the cell the
// next character goes in), one size and one variant.

package kit

import "unicode"

// InputOTPProps are an InputOTP's options.
type InputOTPProps struct {
	// Length is how many characters the code has: 6 when zero.
	Length int
	// Alphanumeric takes letters as well as digits.
	Alphanumeric bool
	// OnComplete runs with the code once all of its characters are in.
	OnComplete func(code string)
	// Size is the cells' size: 32 square by default, 48 by 56 with a 24
	// DIP character for SizeLarge (a pairing code).
	Size Size
	// Fill stretches the row to its container's width, the cells sharing
	// it, so the code lines up with the fields above and below it.
	Fill bool
}

func (o InputOTPProps) length() int {
	if o.Length > 0 {
		return o.Length
	}
	return 6
}

func (o InputOTPProps) clean(value string) []rune {
	n := o.length()
	clean := make([]rune, 0, n)
	for _, r := range value {
		if unicode.IsDigit(r) || o.Alphanumeric && unicode.IsLetter(r) {
			clean = append(clean, r)
			if len(clean) == n {
				break
			}
		}
	}
	return clean
}
