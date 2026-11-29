# Runeglow bot avatars and border beam

Bot avatars (`kit.BotAvatar`, `kit.BotAvatarPicker` in
`internal/desktop/kit`) follow the flat bot avatars of Runeglow
(https://github.com/hackerrahul/runeglow, https://runeglow.dev/bot-avatars).

`internal/desktop/kit/bot_avatar_shapes.go` copies the body outlines, thin
parts and face placements of 16 of Runeglow's types from
`packages/runeglow/src/bot-avatars/shapes.ts` and `presets.ts`;
`bot_avatar.go` uses the types' body colors and redraws the flat look (the
depth under the body, the pill eyes and their blink) and an idle motion in
the manner of `draw.ts` and `engine.ts`. `internal/desktop/kit/border_beam.go`, the composer's light while a reply
runs, redraws the 'md' colorful border beam of
`packages/runeglow/src/border-beam/styles.ts`: its lights' colors, places
and sizes, its turning window and highlight stops, its turn and fade times
and its hue drift. No other Runeglow code is copied.
The shaded, plastic, fabric and robot-head families, and the Apache-2.0
parts of the package, are not used.

Runeglow is licensed under MIT, Copyright (c) 2026 Runeglow contributors and
Copyright (c) 2026 Jakub Antalik; the notice is retained in
[runeglow-MIT.txt](runeglow-MIT.txt).
