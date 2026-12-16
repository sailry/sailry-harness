// Adapted from Runeglow bot-avatars (https://runeglow.dev/bot-avatars#flat,
// https://github.com/hackerrahul/runeglow), Copyright (c) Rahul Gangotri, MIT License.

package kit

import (
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// BotAvatarFace selects what features are drawn on a Runeglow Flat bot avatar.
type BotAvatarFace string

const (
	BotFaceDefault BotAvatarFace = ""
	BotFaceEyes    BotAvatarFace = "eyes"
	BotFaceMouth   BotAvatarFace = "mouth"
	BotFaceNone    BotAvatarFace = "none"
)

// BotAvatarState selects the bot avatar's pose and animation loop.
type BotAvatarState string

const (
	BotStateDefault  BotAvatarState = "default"
	BotStateUnread   BotAvatarState = "unread"
	BotStateWorking  BotAvatarState = "working"
	BotStateSleeping BotAvatarState = "sleeping"
)

// BotAvatarOptions configures a customizable Runeglow Flat animated bot avatar.
type BotAvatarOptions struct {
	Shape       string
	Color       string // Hex ("#41C4FF"), palette color name ("blue".."silver"), or "" for preset default
	Ink         string // Optional face ink hex; "" auto-selects #1E1A33 or #F7F5F2 by WCAG luminance
	Face        BotAvatarFace
	State       BotAvatarState
	Size        float32
	Depth       float32 // Body thickness multiplier; 0 uses Runeglow default (0.65)
	Shadow      float32 // Shadow side strength; 0 uses Runeglow default (0.35)
	Speed       float32 // Animation speed multiplier; 0 uses 1.0
	JumpEvery   float32 // Seconds between idle jumps in default state; 0 disables idle jumps
	Turn        float32 // Head-turn reach multiplier; <=0 uses size-appropriate default
	Paused      bool
	Seed        uint32
	Interactive bool // Click triggers a Runeglow poke() jump-and-spin
}

type runeglowPreset struct {
	Label     string
	Color     string
	Face      BotAvatarFace
	FaceX     float64
	FaceY     float64
	FaceScale float64
}

var runeglowPresets = map[string]runeglowPreset{
	"clover":   {Label: "Clover", Color: "#41C4FF", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 1},
	"flower":   {Label: "Flower", Color: "#2FCB7A", Face: BotFaceEyes, FaceX: 50, FaceY: 51, FaceScale: 0.95},
	"triangle": {Label: "Triangle", Color: "#DC48FF", Face: BotFaceEyes, FaceX: 50, FaceY: 61, FaceScale: 0.9},
	"square":   {Label: "Square", Color: "#35B8FF", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 1},
	"blob":     {Label: "Blob", Color: "#2FCB7A", Face: BotFaceEyes, FaceX: 49.5, FaceY: 50, FaceScale: 1},
	"ghost":    {Label: "Ghost", Color: "#F4F2FA", Face: BotFaceEyes, FaceX: 50, FaceY: 48, FaceScale: 0.95},
	"circle":   {Label: "Circle", Color: "#9A62FF", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 1},
	"drop":     {Label: "Drop", Color: "#1ED3C6", Face: BotFaceEyes, FaceX: 50, FaceY: 62, FaceScale: 0.9},
	"star":     {Label: "Star", Color: "#EFDB8E", Face: BotFaceEyes, FaceX: 50, FaceY: 52, FaceScale: 0.82},
	"droid":    {Label: "Droid", Color: "#D5DBEA", Face: BotFaceEyes, FaceX: 50, FaceY: 60, FaceScale: 0.95},
	"mech":     {Label: "Mech", Color: "#95A6C4", Face: BotFaceEyes, FaceX: 50, FaceY: 59, FaceScale: 1},
	"alien":    {Label: "Alien", Color: "#9CD66A", Face: BotFaceEyes, FaceX: 50, FaceY: 45, FaceScale: 1.05},
	"hexagon":  {Label: "Hexagon", Color: "#EB7575", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 0.95},
	"cat":      {Label: "Cat", Color: "#EAA06F", Face: BotFaceEyes, FaceX: 50, FaceY: 58, FaceScale: 1},
	"cloud":    {Label: "Cloud", Color: "#CFD5E4", Face: BotFaceEyes, FaceX: 50, FaceY: 58, FaceScale: 0.95},
	"pill":     {Label: "Pill", Color: "#ACAAF3", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 0.9},
	"pebble":   {Label: "Pebble", Color: "#ABC793", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 0.95},
	"puddle":   {Label: "Puddle", Color: "#EE8BDB", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 0.95},
	"dot":      {Label: "Dot", Color: "#F4F4F6", Face: BotFaceNone, FaceX: 50, FaceY: 50, FaceScale: 0.8},
	"planet":   {Label: "Planet", Color: "#8FA2FF", Face: BotFaceEyes, FaceX: 50, FaceY: 50, FaceScale: 0.8},
	"spark":    {Label: "Spark", Color: "#FF8E72", Face: BotFaceEyes, FaceX: 50, FaceY: 51, FaceScale: 0.6},
}

// Named color palette aligned with Runeglow's vibrant flat palette.
var botNamedColors = map[string]string{
	"blue":    "#41C4FF",
	"violet":  "#9A62FF",
	"magenta": "#DC48FF",
	"pink":    "#EE8BDB",
	"red":     "#EB7575",
	"coral":   "#FF8E72",
	"apricot": "#EAA06F",
	"yellow":  "#EFDB8E",
	"lime":    "#9CD66A",
	"green":   "#2FCB7A",
	"teal":    "#1ED3C6",
	"silver":  "#CFD5E4",
}

var runeglowShapePathsRaw = map[string]string{
	"clover":   "M26.53 22.38A25 25 0 0 1 73.47 22.38A7 7 0 0 0 77.62 26.53A25 25 0 0 1 77.62 73.47A7 7 0 0 0 73.47 77.62A25 25 0 0 1 26.53 77.62A7 7 0 0 0 22.38 73.47A25 25 0 0 1 22.38 26.53A7 7 0 0 0 26.53 22.38Z",
	"flower":   "M31.2 19.82A20.5 20.5 0 0 1 68.8 19.82A5 5 0 0 0 72.9 22.8A20.5 20.5 0 0 1 84.51 58.55A5 5 0 0 0 82.95 63.37A20.5 20.5 0 0 1 52.54 85.47A5 5 0 0 0 47.46 85.47A20.5 20.5 0 0 1 17.05 63.37A5 5 0 0 0 15.49 58.55A20.5 20.5 0 0 1 27.1 22.8A5 5 0 0 0 31.2 19.82Z",
	"triangle": "M38.75 27.43A13 13 0 0 1 61.25 27.43L82.7 64.49A13 13 0 0 1 71.45 84L28.55 84A13 13 0 0 1 17.3 64.49L38.75 27.43Z",
	"square":   "M93 50C93 53.66 92.96 58.23 92.88 60.97C92.8 63.71 92.67 64.81 92.51 66.44C92.35 68.08 92.15 69.44 91.9 70.77C91.66 72.1 91.37 73.3 91.04 74.44C90.72 75.58 90.35 76.63 89.94 77.63C89.53 78.63 89.07 79.55 88.58 80.43C88.08 81.31 87.54 82.13 86.96 82.9C86.37 83.67 85.75 84.39 85.07 85.07C84.39 85.75 83.67 86.37 82.9 86.96C82.13 87.54 81.31 88.08 80.43 88.58C79.55 89.07 78.63 89.53 77.63 89.94C76.63 90.35 75.58 90.72 74.44 91.04C73.3 91.37 72.1 91.66 70.77 91.9C69.44 92.15 68.08 92.35 66.44 92.51C64.81 92.67 63.71 92.8 60.97 92.88C58.23 92.96 53.66 93 50 93C46.34 93 41.77 92.96 39.03 92.88C36.29 92.8 35.19 92.67 33.56 92.51C31.92 92.35 30.56 92.15 29.23 91.9C27.9 91.66 26.7 91.37 25.56 91.04C24.42 90.72 23.37 90.35 22.37 89.94C21.37 89.53 20.45 89.07 19.57 88.58C18.69 88.08 17.87 87.54 17.1 86.96C16.33 86.37 15.61 85.75 14.93 85.07C14.25 84.39 13.63 83.67 13.04 82.9C12.46 82.13 11.92 81.31 11.42 80.43C10.93 79.55 10.47 78.63 10.06 77.63C9.65 76.63 9.28 75.58 8.96 74.44C8.63 73.3 8.34 72.1 8.1 70.77C7.85 69.44 7.65 68.08 7.49 66.44C7.33 64.81 7.2 63.71 7.12 60.97C7.04 58.23 7 53.66 7 50C7 46.34 7.04 41.77 7.12 39.03C7.2 36.29 7.33 35.19 7.49 33.56C7.65 31.92 7.85 30.56 8.1 29.23C8.34 27.9 8.63 26.7 8.96 25.56C9.28 24.42 9.65 23.37 10.06 22.37C10.47 21.37 10.93 20.45 11.42 19.57C11.92 18.69 12.46 17.87 13.04 17.1C13.63 16.33 14.25 15.61 14.93 14.93C15.61 14.25 16.33 13.63 17.1 13.04C17.87 12.46 18.69 11.92 19.57 11.42C20.45 10.93 21.37 10.47 22.37 10.06C23.37 9.65 24.42 9.28 25.56 8.96C26.7 8.63 27.9 8.34 29.23 8.1C30.56 7.85 31.92 7.65 33.56 7.49C35.19 7.33 36.29 7.2 39.03 7.12C41.77 7.04 46.34 7 50 7C53.66 7 58.23 7.04 60.97 7.12C63.71 7.2 64.81 7.33 66.44 7.49C68.08 7.65 69.44 7.85 70.77 8.1C72.1 8.34 73.3 8.63 74.44 8.96C75.58 9.28 76.63 9.65 77.63 10.06C78.63 10.47 79.55 10.93 80.43 11.42C81.31 11.92 82.13 12.46 82.9 13.04C83.67 13.63 84.39 14.25 85.07 14.93C85.75 15.61 86.37 16.33 86.96 17.1C87.54 17.87 88.08 18.69 88.58 19.57C89.07 20.45 89.53 21.37 89.94 22.37C90.35 23.37 90.72 24.42 91.04 25.56C91.37 26.7 91.66 27.9 91.9 29.23C92.15 30.56 92.35 31.92 92.51 33.56C92.67 35.19 92.8 36.29 92.88 39.03C92.96 41.77 93 46.34 93 50Z",
	"blob":     "M93.92 50C94.18 51.9 94.24 53.9 93.99 55.79C93.73 57.68 93.18 59.61 92.39 61.36C91.6 63.1 90.48 64.78 89.27 66.27C88.07 67.76 86.58 69.08 85.14 70.29C83.7 71.49 82.1 72.5 80.62 73.5C79.14 74.49 77.64 75.34 76.24 76.24C74.84 77.15 73.51 78 72.2 78.93C70.88 79.86 69.66 80.83 68.36 81.8C67.06 82.76 65.78 83.82 64.39 84.74C63 85.67 61.55 86.63 60.01 87.35C58.47 88.08 56.82 88.73 55.15 89.1C53.48 89.47 51.71 89.64 50 89.57C48.29 89.5 46.55 89.16 44.91 88.68C43.27 88.21 41.67 87.47 40.16 86.72C38.65 85.96 37.24 85.02 35.86 84.13C34.48 83.24 33.19 82.29 31.89 81.37C30.58 80.46 29.32 79.56 28.03 78.63C26.74 77.71 25.44 76.82 24.16 75.84C22.88 74.86 21.57 73.87 20.36 72.74C19.15 71.62 17.95 70.42 16.91 69.1C15.88 67.79 14.92 66.35 14.15 64.85C13.38 63.35 12.76 61.73 12.29 60.1C11.81 58.48 11.52 56.78 11.29 55.1C11.06 53.41 10.98 51.71 10.91 50C10.83 48.29 10.83 46.59 10.83 44.84C10.84 43.1 10.85 41.34 10.93 39.53C11.02 37.72 11.09 35.86 11.34 33.99C11.59 32.12 11.88 30.16 12.43 28.31C12.99 26.46 13.69 24.56 14.66 22.88C15.64 21.21 16.86 19.58 18.27 18.27C19.69 16.96 21.4 15.84 23.17 15.03C24.93 14.22 26.95 13.71 28.89 13.43C30.83 13.15 32.9 13.21 34.82 13.36C36.74 13.5 38.66 13.92 40.43 14.28C42.2 14.65 43.87 15.16 45.46 15.54C47.06 15.93 48.52 16.31 50 16.58C51.48 16.85 52.87 17.02 54.32 17.17C55.77 17.32 57.22 17.36 58.71 17.49C60.2 17.62 61.74 17.7 63.28 17.95C64.81 18.19 66.39 18.5 67.91 18.98C69.43 19.46 70.95 20.08 72.38 20.83C73.81 21.58 75.19 22.5 76.5 23.5C77.81 24.5 79.03 25.63 80.22 26.81C81.41 27.99 82.54 29.25 83.65 30.57C84.76 31.89 85.85 33.26 86.89 34.72C87.93 36.18 88.98 37.69 89.9 39.31C90.82 40.92 91.73 42.64 92.4 44.42C93.07 46.2 93.66 48.1 93.92 50Z",
	"ghost":    "M17 50C17 31.78 31.78 17 50 17C68.22 17 83 31.78 83 50V81.5Q72 93.5 61 81.5Q50 93.5 39 81.5Q28 93.5 17 81.5Z",
	"circle":   "M50 8A42 42 0 1 1 50 92A42 42 0 1 1 50 8Z",
	"drop":     "M50 8.5C52.2 8.5 53.4 10.3 56.4 15.2C62.9 25.5 84 44.6 84 61.5C84 80.3 68.8 92 50 92C31.2 92 16 80.3 16 61.5C16 44.6 37.1 25.5 43.6 15.2C46.6 10.3 47.8 8.5 50 8.5Z",
	"star":     "M45.77 9.7A5 5 0 0 1 54.23 9.7L65.02 26.81A4 4 0 0 0 67.42 28.55L87.02 33.53A5 5 0 0 1 89.63 41.57L76.7 57.12A4 4 0 0 0 75.78 59.94L77.11 80.12A5 5 0 0 1 70.26 85.09L51.48 77.59A4 4 0 0 0 48.52 77.59L29.74 85.09A5 5 0 0 1 22.89 80.12L24.22 59.94A4 4 0 0 0 23.3 57.12L10.37 41.57A5 5 0 0 1 12.98 33.53L32.58 28.55A4 4 0 0 0 34.98 26.81L45.77 9.7Z",
	"droid":    "M16 50C16 38.95 24.95 30 36 30H64C75.05 30 84 38.95 84 50V70C84 81.05 75.05 90 64 90H36C24.95 90 16 81.05 16 70ZM4 62A7 7 0 1 1 18 62A7 7 0 1 1 4 62ZM82 62A7 7 0 1 1 96 62A7 7 0 1 1 82 62Z",
	"mech":     "M10 48C10 38.06 18.06 30 28 30H72C81.94 30 90 38.06 90 48V70C90 79.94 81.94 88 72 88H28C18.06 88 10 79.94 10 70ZM3 54C3 51.79 4.79 50 7 50H11V72H7C4.79 72 3 70.21 3 68ZM89 50H93C95.21 50 97 51.79 97 54V68C97 70.21 95.21 72 93 72H89Z",
	"alien":    "M50 10C70 10 83 27 83 46C83 65 64 92 50 92C36 92 17 65 17 46C17 27 30 10 50 10Z",
	"hexagon":  "M91.4 45.5A9 9 0 0 1 91.4 54.5L74.6 83.61A9 9 0 0 1 66.8 88.11L33.2 88.11A9 9 0 0 1 25.4 83.61L8.6 54.5A9 9 0 0 1 8.6 45.5L25.4 16.39A9 9 0 0 1 33.2 11.89L66.8 11.89A9 9 0 0 1 74.6 16.39L91.4 45.5Z",
	"cat":      "M50 20A36 36 0 1 1 50 92A36 36 0 1 1 50 20ZM24.72 44.64A4.5 4.5 0 0 1 17.35 40.67L20.21 16.66A4.5 4.5 0 0 1 26.86 13.26L42.3 21.83A4.5 4.5 0 0 1 43.02 29.21L24.72 44.64ZM82.65 40.67A4.5 4.5 0 0 1 75.28 44.64L56.98 29.21A4.5 4.5 0 0 1 57.7 21.83L73.14 13.26A4.5 4.5 0 0 1 79.79 16.66L82.65 40.67Z",
	"cloud":    "M19 44A25 25 0 1 1 69 44A25 25 0 1 1 19 44ZM47 50A21 21 0 1 1 89 50A21 21 0 1 1 47 50ZM7 68A17 17 0 1 1 41 68A17 17 0 1 1 7 68ZM32 73A18 18 0 1 1 68 73A18 18 0 1 1 32 73ZM60 70A16 16 0 1 1 92 70A16 16 0 1 1 60 70Z",
	"pill":     "M28 28H72C84.15 28 94 37.85 94 50C94 62.15 84.15 72 72 72H28C15.85 72 6 62.15 6 50C6 37.85 15.85 28 28 28Z",
	"pebble":   "M94.6 50C94.71 51.92 94.56 53.93 94.17 55.82C93.79 57.7 93.13 59.6 92.28 61.33C91.44 63.06 90.32 64.72 89.1 66.19C87.87 67.67 86.41 69.01 84.92 70.16C83.42 71.31 81.75 72.29 80.11 73.1C78.47 73.92 76.73 74.55 75.06 75.06C73.39 75.58 71.7 75.91 70.1 76.2C68.5 76.48 66.93 76.62 65.45 76.76C63.96 76.9 62.55 76.94 61.2 77.03C59.84 77.11 58.57 77.16 57.31 77.26C56.05 77.36 54.86 77.48 53.64 77.63C52.42 77.79 51.24 77.98 50 78.18C48.76 78.39 47.52 78.64 46.2 78.85C44.89 79.06 43.53 79.3 42.11 79.46C40.69 79.61 39.2 79.75 37.67 79.77C36.14 79.78 34.54 79.74 32.95 79.54C31.35 79.33 29.7 79.03 28.1 78.55C26.49 78.07 24.86 77.45 23.33 76.67C21.8 75.88 20.29 74.94 18.92 73.85C17.54 72.77 16.23 71.51 15.08 70.16C13.94 68.8 12.9 67.29 12.04 65.72C11.17 64.16 10.45 62.46 9.91 60.74C9.36 59.03 8.98 57.22 8.76 55.43C8.55 53.64 8.5 51.8 8.6 50C8.71 48.2 8.98 46.39 9.38 44.65C9.79 42.91 10.35 41.19 11.02 39.56C11.7 37.92 12.52 36.34 13.43 34.85C14.34 33.37 15.39 31.96 16.5 30.66C17.61 29.36 18.84 28.15 20.11 27.07C21.39 25.98 22.76 25 24.15 24.15C25.54 23.3 27.01 22.56 28.48 21.95C29.94 21.33 31.46 20.85 32.95 20.46C34.44 20.08 35.95 19.83 37.43 19.66C38.91 19.48 40.38 19.43 41.81 19.43C43.24 19.43 44.64 19.53 46.01 19.66C47.37 19.78 48.7 19.98 50 20.18C51.3 20.39 52.57 20.63 53.83 20.87C55.1 21.11 56.34 21.37 57.6 21.62C58.87 21.87 60.13 22.12 61.43 22.39C62.74 22.66 64.07 22.93 65.45 23.24C66.83 23.56 68.25 23.88 69.72 24.3C71.19 24.72 72.71 25.17 74.25 25.75C75.78 26.34 77.37 27 78.91 27.81C80.46 28.63 82.04 29.56 83.5 30.66C84.97 31.75 86.43 33 87.7 34.38C88.98 35.77 90.19 37.32 91.17 38.97C92.14 40.62 92.98 42.43 93.56 44.27C94.13 46.1 94.5 48.08 94.6 50Z",
	"puddle":   "M85.34 50C85.65 51.54 85.9 53.13 86.01 54.74C86.11 56.35 86.11 58 85.95 59.63C85.8 61.26 85.51 62.93 85.07 64.52C84.62 66.12 84.03 67.72 83.3 69.23C82.58 70.74 81.7 72.21 80.72 73.57C79.74 74.94 78.62 76.23 77.43 77.43C76.24 78.62 74.93 79.72 73.58 80.73C72.23 81.74 70.79 82.65 69.33 83.48C67.86 84.31 66.34 85.04 64.79 85.71C63.24 86.37 61.65 86.95 60.04 87.46C58.42 87.96 56.77 88.4 55.1 88.75C53.43 89.09 51.72 89.37 50 89.54C48.28 89.71 46.52 89.81 44.76 89.76C43.01 89.72 41.22 89.58 39.47 89.29C37.72 89 35.95 88.58 34.26 88C32.57 87.42 30.89 86.69 29.33 85.8C27.77 84.92 26.26 83.87 24.91 82.7C23.56 81.53 22.3 80.19 21.23 78.77C20.16 77.35 19.22 75.79 18.47 74.2C17.71 72.61 17.13 70.91 16.7 69.23C16.26 67.55 16.02 65.81 15.88 64.13C15.75 62.45 15.78 60.76 15.88 59.14C15.97 57.52 16.21 55.94 16.45 54.42C16.7 52.89 17.03 51.43 17.34 50C17.65 48.57 18 47.2 18.32 45.83C18.63 44.46 18.94 43.13 19.24 41.76C19.53 40.39 19.79 39.03 20.08 37.61C20.36 36.18 20.62 34.74 20.95 33.23C21.28 31.72 21.61 30.16 22.07 28.57C22.52 26.98 23.02 25.32 23.69 23.69C24.35 22.06 25.11 20.38 26.05 18.79C26.99 17.21 28.08 15.62 29.33 14.2C30.58 12.78 32 11.41 33.54 10.26C35.08 9.12 36.8 8.11 38.57 7.35C40.34 6.6 42.27 6.04 44.17 5.73C46.08 5.43 48.08 5.37 50 5.54C51.92 5.71 53.87 6.15 55.69 6.75C57.52 7.36 59.3 8.22 60.94 9.19C62.57 10.15 64.11 11.33 65.51 12.56C66.91 13.78 68.17 15.15 69.33 16.52C70.48 17.89 71.5 19.34 72.44 20.76C73.38 22.18 74.19 23.62 74.97 25.03C75.75 26.43 76.44 27.83 77.12 29.19C77.8 30.56 78.42 31.89 79.05 33.23C79.67 34.57 80.28 35.87 80.87 37.21C81.46 38.55 82.05 39.88 82.6 41.27C83.14 42.65 83.68 44.05 84.14 45.51C84.6 46.96 85.03 48.46 85.34 50Z",
	"dot":      "M50 20A30 30 0 1 1 50 80A30 30 0 1 1 50 20Z",
	"planet":   "M50 21A29 29 0 1 1 50 79A29 29 0 1 1 50 21ZM94.7 35.5A47 13 -18 1 1 5.3 64.5A47 13 -18 1 1 94.7 35.5ZM85.2 38.6A37 6.5 -18 1 0 14.8 61.4A37 6.5 -18 1 0 85.2 38.6Z",
	"spark":    "M50 6C54 34 66 46 94 50C66 54 54 66 50 94C46 66 34 54 6 50C34 46 46 34 50 6Z",
}

var runeglowShapePartsRaw = map[string][]string{
	"droid": {
		"M47.5 14H52.5V32H47.5Z",
		"M43 11A7 7 0 1 1 57 11A7 7 0 1 1 43 11Z",
	},
	"mech": {
		"M19.5 32L24.5 32L17 13L12 13Z",
		"M75.5 32L80.5 32L88 13L83 13Z",
		"M10 11.5A4.5 4.5 0 1 1 19 11.5A4.5 4.5 0 1 1 10 11.5Z",
		"M81 11.5A4.5 4.5 0 1 1 90 11.5A4.5 4.5 0 1 1 81 11.5Z",
	},
}

// ── Vector path parser (SVG M/L/H/V/C/Q/A/Z → affine-transformable cubics) ──

type pathOpKind uint8

const (
	opMove pathOpKind = iota
	opLine
	opCube
	opClose
)

type pathSeg struct {
	kind pathOpKind
	x1   float64
	y1   float64
	x2   float64
	y2   float64
	x    float64
	y    float64
}

type parsedShape []pathSeg

var (
	parsedShapesOnce sync.Once
	parsedBodies     map[string]parsedShape
	parsedParts      map[string][]parsedShape
)

func ensureParsedShapes() {
	parsedShapesOnce.Do(func() {
		parsedBodies = make(map[string]parsedShape, len(runeglowShapePathsRaw))
		for k, d := range runeglowShapePathsRaw {
			parsedBodies[k] = parseSVGPath(d)
		}
		parsedParts = make(map[string][]parsedShape, len(runeglowShapePartsRaw))
		for k, list := range runeglowShapePartsRaw {
			out := make([]parsedShape, len(list))
			for i, d := range list {
				out[i] = parseSVGPath(d)
			}
			parsedParts[k] = out
		}
	})
}

func parseSVGPath(d string) parsedShape {
	var segs parsedShape
	i, n := 0, len(d)
	skipSep := func() {
		for i < n && (d[i] == ' ' || d[i] == ',' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r') {
			i++
		}
	}
	readNum := func() float64 {
		skipSep()
		start := i
		if i < n && (d[i] == '+' || d[i] == '-') {
			i++
		}
		for i < n && d[i] >= '0' && d[i] <= '9' {
			i++
		}
		if i < n && d[i] == '.' {
			i++
			for i < n && d[i] >= '0' && d[i] <= '9' {
				i++
			}
		}
		v, _ := strconv.ParseFloat(d[start:i], 64)
		return v
	}
	readFlag := func() int {
		skipSep()
		if i < n && (d[i] == '0' || d[i] == '1') {
			v := int(d[i] - '0')
			i++
			return v
		}
		return 0
	}
	hasNum := func() bool {
		skipSep()
		if i >= n {
			return false
		}
		c := d[i]
		return (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+'
	}

	var cx, cy, sx, sy float64
	var cmd byte
	for {
		skipSep()
		if i >= n {
			break
		}
		if (d[i] >= 'A' && d[i] <= 'Z') || (d[i] >= 'a' && d[i] <= 'z') {
			cmd = d[i]
			i++
		}
		switch cmd {
		case 'M':
			x, y := readNum(), readNum()
			segs = append(segs, pathSeg{kind: opMove, x: x, y: y})
			cx, cy, sx, sy = x, y, x, y
			for hasNum() {
				x, y = readNum(), readNum()
				segs = append(segs, pathSeg{kind: opLine, x: x, y: y})
				cx, cy = x, y
			}
		case 'L':
			for hasNum() {
				x, y := readNum(), readNum()
				segs = append(segs, pathSeg{kind: opLine, x: x, y: y})
				cx, cy = x, y
			}
		case 'H':
			for hasNum() {
				x := readNum()
				segs = append(segs, pathSeg{kind: opLine, x: x, y: cy})
				cx = x
			}
		case 'V':
			for hasNum() {
				y := readNum()
				segs = append(segs, pathSeg{kind: opLine, x: cx, y: y})
				cy = y
			}
		case 'C':
			for hasNum() {
				x1, y1 := readNum(), readNum()
				x2, y2 := readNum(), readNum()
				x, y := readNum(), readNum()
				segs = append(segs, pathSeg{kind: opCube, x1: x1, y1: y1, x2: x2, y2: y2, x: x, y: y})
				cx, cy = x, y
			}
		case 'Q':
			for hasNum() {
				qx, qy := readNum(), readNum()
				x, y := readNum(), readNum()
				c1x := cx + (2.0/3.0)*(qx-cx)
				c1y := cy + (2.0/3.0)*(qy-cy)
				c2x := x + (2.0/3.0)*(qx-x)
				c2y := y + (2.0/3.0)*(qy-y)
				segs = append(segs, pathSeg{kind: opCube, x1: c1x, y1: c1y, x2: c2x, y2: c2y, x: x, y: y})
				cx, cy = x, y
			}
		case 'A':
			for hasNum() {
				rx, ry := readNum(), readNum()
				rot := readNum()
				largeArc := readFlag() != 0
				sweep := readFlag() != 0
				x, y := readNum(), readNum()
				segs = appendArcCubics(segs, cx, cy, rx, ry, rot, largeArc, sweep, x, y)
				cx, cy = x, y
			}
		case 'Z', 'z':
			segs = append(segs, pathSeg{kind: opClose})
			cx, cy = sx, sy
		default:
			i++
		}
	}
	return segs
}

// appendArcCubics converts an SVG 1.1 elliptical arc (F.6.5 / F.6.6) into cubic Beziers.
func appendArcCubics(segs parsedShape, x1, y1, rx, ry, angleDeg float64, largeArc, sweep bool, x2, y2 float64) parsedShape {
	if (x1 == x2 && y1 == y2) || rx == 0 || ry == 0 {
		return append(segs, pathSeg{kind: opLine, x: x2, y: y2})
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := angleDeg * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)

	dx2 := (x1 - x2) / 2
	dy2 := (y1 - y2) / 2
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rx2, ry2 := rx*rx, ry*ry
	x1p2, y1p2 := x1p*x1p, y1p*y1p
	if lam := x1p2/rx2 + y1p2/ry2; lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
		rx2, ry2 = rx*rx, ry*ry
	}

	num := math.Max(0, rx2*ry2-rx2*y1p2-ry2*x1p2)
	den := rx2*y1p2 + ry2*x1p2
	coef := 0.0
	if den > 1e-12 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)

	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2

	vecAngle := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		lenProd := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		if lenProd < 1e-12 {
			return 0
		}
		ang := math.Acos(math.Max(-1, math.Min(1, dot/lenProd)))
		if ux*vy-uy*vx < 0 {
			ang = -ang
		}
		return ang
	}

	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	theta1 := vecAngle(1, 0, ux, uy)
	dTheta := vecAngle(ux, uy, vx, vy)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	nSegs := max(1, int(math.Ceil(math.Abs(dTheta)/(math.Pi/2))))
	delta := dTheta / float64(nSegs)
	alpha := (4.0 / 3.0) * math.Tan(delta/4.0)

	mapPt := func(px, py float64) (float64, float64) {
		return cx + cosPhi*rx*px - sinPhi*ry*py, cy + sinPhi*rx*px + cosPhi*ry*py
	}

	for k := 0; k < nSegs; k++ {
		t1 := theta1 + float64(k)*delta
		t2 := t1 + delta
		c1, s1 := math.Cos(t1), math.Sin(t1)
		c2, s2 := math.Cos(t2), math.Sin(t2)
		p1x, p1y := mapPt(c1-alpha*s1, s1+alpha*c1)
		p2x, p2y := mapPt(c2+alpha*s2, s2-alpha*c2)
		ex, ey := mapPt(c2, s2)
		segs = append(segs, pathSeg{kind: opCube, x1: p1x, y1: p1y, x2: p2x, y2: p2y, x: ex, y: ey})
	}
	return segs
}

type affine2D [6]float64 // [a, b, c, d, e, f]: x' = a*x + c*y + e, y' = b*x + d*y + f

func mulAffine(m, n affine2D) affine2D {
	return affine2D{
		m[0]*n[0] + m[2]*n[1],
		m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3],
		m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4],
		m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func (m affine2D) pt(x, y float64) (float32, float32) {
	return float32(m[0]*x + m[2]*y + m[4]), float32(m[1]*x + m[3]*y + m[5])
}

func buildTransformedPath(dst *ui.Path, shape parsedShape, m affine2D) *ui.Path {
	dst.Reset()
	for _, s := range shape {
		switch s.kind {
		case opMove:
			x, y := m.pt(s.x, s.y)
			dst.MoveTo(x, y)
		case opLine:
			x, y := m.pt(s.x, s.y)
			dst.LineTo(x, y)
		case opCube:
			x1, y1 := m.pt(s.x1, s.y1)
			x2, y2 := m.pt(s.x2, s.y2)
			x, y := m.pt(s.x, s.y)
			dst.CubeTo(x1, y1, x2, y2, x, y)
		case opClose:
			dst.Close()
		}
	}
	return dst
}

// ── Color helpers (color.ts) ──

var (
	runeglowDarkInk  = ui.Hex("#1E1A33")
	runeglowLightInk = ui.Hex("#F7F5F2")
)

func resolveRuneglowColor(shape, colorSpec string) ui.Color {
	c := strings.TrimSpace(colorSpec)
	if c == "" || c == "default" {
		if p, ok := runeglowPresets[shape]; ok {
			return ui.Hex(p.Color)
		}
		return ui.Hex("#41C4FF")
	}
	if hex, ok := botNamedColors[c]; ok {
		return ui.Hex(hex)
	}
	if strings.HasPrefix(c, "#") {
		return ui.Hex(c)
	}
	if p, ok := runeglowPresets[shape]; ok {
		return ui.Hex(p.Color)
	}
	return ui.Hex("#41C4FF")
}

func wcagLuminance(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func runeglowAutoInk(body ui.Color) ui.Color {
	if wcagLuminance(body) < 0.13 {
		return runeglowLightInk
	}
	return runeglowDarkInk
}

func colorToHSL(c ui.Color) (h, s, l float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func hslToColor(h, s, l float64) ui.Color {
	clamp := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
	s, l = clamp(s), clamp(l)
	if s == 0 {
		v := uint8(math.Round(l * 255))
		return ui.RGB(v, v, v)
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		t = math.Mod(math.Mod(t, 1)+1, 1)
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	return ui.RGB(
		uint8(math.Round(clamp(hue(h+1.0/3.0))*255)),
		uint8(math.Round(clamp(hue(h))*255)),
		uint8(math.Round(clamp(hue(h-1.0/3.0))*255)),
	)
}

func shadeHSL(c ui.Color, dl, ds float64) (float64, float64, float64) {
	h, s, l := colorToHSL(c)
	if dl < 0 {
		ds += -dl * 0.25
	}
	return h, math.Max(0, math.Min(1, s+ds)), math.Max(0, math.Min(1, l+dl))
}

// ── Animation Engine (engine.ts) ──

const (
	rgDeg           = math.Pi / 180
	rgTau           = math.Pi * 2
	rgHopT          = 0.68
	rgHopSpinH      = 26.0
	rgFlipPreFactor = 0.2
	rgGazeYaw       = 35 * rgDeg
	rgGazePitch     = 14 * rgDeg
	rgGazeRoll      = 3.2 * rgDeg
	rgGazeMin       = 2.6
	rgGazeMax       = 4.4

	rgJumpHeight      = 26.0
	rgJumpTime        = 0.68
	rgJumpStretch     = 1.0
	rgJumpSquash      = 1.15
	rgJumpSquashTime  = 0.37
	rgJumpGroundTime  = 0.11
	rgJumpRiseTime    = 0.33
	rgJumpClickSquash = 0.24
	rgJumpSpin        = 1.0
	rgJumpLean        = 6.0
	rgJumpEvery       = 8.0
	rgSquashPeakPulse = 2.0 / 7.0
)

type botPose struct {
	yaw, pitch, roll float64
	x, y, sx, sy     float64
	eyeOpen          float64
	blinkL, blinkR   float64
	lookX, lookY     float64
	breath, laugh    float64
	w                [3]float64 // default, working, sleeping
}

type botWander struct {
	rand    func() float64
	value   float64
	vel     float64
	target  float64
	next    float64
	amp     float64
	holdMin float64
	holdMax float64
	rate    float64
	spring  bool
}

func (w *botWander) update(t, dt float64) {
	if t >= w.next {
		w.target = (w.rand()*2 - 1) * w.amp
		w.next = t + w.holdMin + w.rand()*(w.holdMax-w.holdMin)
	}
	if w.spring {
		omega, zeta := w.rate*1.6, 0.9
		w.vel += (omega*omega*(w.target-w.value) - 2*zeta*omega*w.vel) * dt
		w.value += w.vel * dt
	} else {
		w.value = rgApproach(w.value, w.target, w.rate, dt)
	}
}

func (w *botWander) aim(v float64) {
	w.target = v
	w.next = math.Inf(1)
}

func (w *botWander) set(amp, holdMin, holdMax, rate float64) {
	w.amp, w.holdMin, w.holdMax, w.rate = amp, holdMin, holdMax, rate
	w.next = 0
}

type botEvent struct {
	p        float64
	duration float64
}

func newBotEvent(dur float64) botEvent { return botEvent{p: -1, duration: dur} }
func (e *botEvent) fire()              { e.p = 0 }
func (e *botEvent) active() bool       { return e.p >= 0 }
func (e *botEvent) update(dt float64) {
	if e.p < 0 {
		return
	}
	e.p += dt / e.duration
	if e.p >= 1 {
		e.p = -1
	}
}

func rgMulberry32(seed uint32) func() float64 {
	a := seed*0x9e3779b1 | 1
	return func() float64 {
		a += 0x6d2b79f5
		t := a
		t = (t ^ (t >> 15)) * (t | 1)
		t ^= t + (t^(t>>7))*(t|61)
		return float64(t^(t>>14)) / 4294967296.0
	}
}

func rgApproach(cur, target, rate, dt float64) float64 {
	return cur + (target-cur)*(1-math.Exp(-rate*dt))
}

func rgEaseInOut(p float64) float64 {
	if p < 0.5 {
		return 4 * p * p * p
	}
	return 1 - math.Pow(-2*p+2, 3)/2
}

func rgEaseSine(p float64) float64 { return 0.5 - 0.5*math.Cos(math.Pi*p) }

func rgSquashPulse(u float64) float64 {
	if u <= 0 || u >= 1 {
		return 0
	}
	k := 7 * u
	x := (k * k * math.Exp(2-k)) / 4
	tail := 1.0
	if u > 0.85 {
		tail = 1 - (u-0.85)/0.15
	}
	return x * tail * tail * (3 - 2*tail)
}

func rgRisePulse(v float64) float64 {
	if v <= 0 {
		return 1
	}
	if v >= 1 {
		return 0
	}
	k := 4.2 * v
	return (1+k)*math.Exp(-k) - v*v*v*0.078
}

func rgGroundShape(v float64) float64 { return 1 + 0.25*rgSquashPulse(v) }

func rgHopSquash(a float64) float64 {
	d := math.Min(math.Abs(a), math.Abs(a-1)) / 0.11
	return math.Exp(-d * d)
}

func rgFlipPre(poked bool) float64 {
	if poked {
		return rgJumpClickSquash
	}
	return rgFlipPreFactor * rgJumpTime
}

func rgFlipDuration(poked bool) float64 {
	sq := rgJumpSquashTime
	if poked {
		sq = rgJumpClickSquash
	}
	return rgFlipPre(poked) + rgJumpTime + rgSquashPeakPulse*sq + rgJumpGroundTime + rgJumpRiseTime + 0.05
}

type botSim struct {
	pose        botPose
	state       BotAvatarState
	rand        func() float64
	t           float64
	wFrom       [3]float64
	tr          float64
	trDuration  float64
	yawW        botWander
	pitchW      botWander
	rollW       botWander
	lookXW      botWander
	lookYW      botWander
	blink       botEvent
	blinkAt     float64
	blinkAgain  bool
	dart        botEvent
	dartAt      float64
	dartX       float64
	dartY       float64
	flip        botEvent
	flipPoked   bool
	flipAt      float64
	flipSide    float64
	unreadHop   botEvent
	unreadHopAt float64
	unreadSide  float64
	jumpEvery   float64
	turnK       float64
	nod         botEvent
	nodAt       float64
	hopPhase    float64
	hopCount    int
	hopGain     float64
	laughEv     botEvent
	laughAt     float64
	prevYaw     float64
	jelly       float64
	jellyV      float64
	gazeLead    float64
	gazeDir     [2]float64
	gazeAt      float64
	breathPhase float64
	baseYaw     float64
	lastNow     time.Time
	scratch     ui.Path
	features    [3]ui.Path
	palette     botSlicePalette
	rest        *botRestPaths
	lastRest    ui.Rect
}

func newBotSim(seed uint32, state BotAvatarState) *botSim {
	r := rgMulberry32(seed + 1)
	s := &botSim{
		pose:       botPose{sx: 1, sy: 1, eyeOpen: 1, w: [3]float64{1, 0, 0}},
		state:      BotStateDefault,
		rand:       r,
		tr:         1,
		trDuration: 1.2,
		yawW:       botWander{rand: r, amp: 36 * rgDeg, holdMin: 1.1, holdMax: 2.6, rate: 3, spring: true},
		pitchW:     botWander{rand: r, amp: 10 * rgDeg, holdMin: 1.1, holdMax: 2.6, rate: 2.6, spring: true},
		rollW:      botWander{rand: r, amp: 5 * rgDeg, holdMin: 1.6, holdMax: 3.2, rate: 2, spring: true},
		lookXW:     botWander{rand: r, amp: 3.6, holdMin: 0.5, holdMax: 2, rate: 14},
		lookYW:     botWander{rand: r, amp: 2.4, holdMin: 0.5, holdMax: 2, rate: 14},
		blink:      newBotEvent(0.17),
		dart:       newBotEvent(0.12),
		flip:       newBotEvent(rgFlipDuration(false)),
		flipSide:   1,
		unreadHop:  newBotEvent(0.90),
		unreadSide: 1,
		turnK:      1,
		nod:        newBotEvent(1.7),
		laughEv:    newBotEvent(0.8),
	}
	s.t = r() * 10
	s.hopPhase = r()
	s.breathPhase = r()
	s.blinkAt = s.t + 1 + r()*3
	s.flipAt = s.nextFlip(s.t, 1)
	s.unreadHopAt = s.t + 1.2 + r()*1.6
	s.nodAt = s.t + 3 + r()*4
	s.dartAt = s.t + 1 + r()*2
	s.laughAt = s.t + 0.6 + r()*1.5
	s.setState(state, true)
	return s
}

func (s *botSim) nextFlip(t, k float64) float64 {
	if s.jumpEvery <= 0 {
		return math.Inf(1)
	}
	return t + s.jumpEvery*k*(0.625+s.rand()*0.75)
}

func (s *botSim) setTurn(k float64) {
	if k < 0 {
		k = 0
	}
	if k == s.turnK {
		return
	}
	s.turnK = k
	if s.state == BotStateDefault || s.state == BotStateUnread || s.state == BotStateWorking {
		s.gazeAt = 0
	}
}

func (s *botSim) setJumpEvery(every float64) {
	if every < 0 {
		every = 0
	}
	if every == s.jumpEvery {
		return
	}
	s.jumpEvery = every
	s.flipAt = s.nextFlip(s.t, 1)
}

func (s *botSim) setState(next BotAvatarState, immediate bool) {
	if next == "" {
		next = BotStateDefault
	}
	if next == s.state && !immediate {
		return
	}
	from := s.state
	s.state = next
	isDefaultLike := next == BotStateDefault || next == BotStateUnread
	if immediate {
		s.pose.w = [3]float64{b2f(isDefaultLike), b2f(next == BotStateWorking), b2f(next == BotStateSleeping)}
		s.tr = 1
	} else {
		s.wFrom = s.pose.w
		s.tr = 0
		switch {
		case from == BotStateSleeping:
			s.trDuration = 1.0
		case next == BotStateWorking:
			s.trDuration = 0.7
		case next == BotStateSleeping:
			s.trDuration = 1.4
		default:
			s.trDuration = 1.2
		}
	}
	switch next {
	case BotStateWorking:
		s.yawW.set(rgGazeYaw*0.85, 1.2, 2.6, 3.0)
		s.pitchW.set(rgGazePitch*0.65, 1.4, 2.8, 2.6)
		s.rollW.set(rgGazeRoll*0.8, 1.6, 3.2, 2.2)
		s.gazeAt = 0
		s.gazeDir = [2]float64{0, 0}
		s.lookXW.set(3.2, 0.5, 1.4, 13)
		s.lookYW.set(1.8, 0.5, 1.4, 13)
		s.hopPhase = 0
		s.hopGain = 0
	case BotStateSleeping:
		s.yawW.set(7*rgDeg, 3, 6, 0.7)
		s.pitchW.set(3*rgDeg, 3, 6, 0.7)
		s.rollW.set(2*rgDeg, 3, 6, 0.6)
		s.lookXW.set(0, 2, 4, 2)
		s.lookYW.set(0, 2, 4, 2)
		s.nodAt = s.t + 2.5 + s.rand()*4
	case BotStateUnread:
		s.yawW.set(rgGazeYaw*0.45, 3.0, 5.5, 1.8)
		s.pitchW.set(rgGazePitch*0.45, 3.2, 5.8, 1.6)
		s.rollW.set(rgGazeRoll*0.5, 3.5, 6.0, 1.5)
		s.gazeAt = s.t + 1.8 + s.rand()*2.5
		s.gazeDir = [2]float64{0, 0}
		s.lookXW.set(2.4, 1.2, 3.2, 10)
		s.lookYW.set(1.4, 1.2, 3.2, 10)
		s.unreadHopAt = s.t + 0.6 + s.rand()*0.8
	default:
		s.yawW.set(rgGazeYaw*0.45, 5.0, 9.0, 1.4)
		s.pitchW.set(rgGazePitch*0.45, 5.5, 9.5, 1.3)
		s.rollW.set(rgGazeRoll*0.5, 6.0, 10.0, 1.2)
		s.gazeAt = s.t + 3.0 + s.rand()*4.0
		s.gazeDir = [2]float64{0, 0}
		s.lookXW.set(1.8, 2.5, 6.0, 8)
		s.lookYW.set(1.1, 2.5, 6.0, 8)
		s.flipAt = s.nextFlip(s.t, 0.6)
	}
}

func (s *botSim) poke() {
	if s.flip.active() && s.flip.p < 0.6 {
		return
	}
	s.flipPoked = true
	s.flip.duration = rgFlipDuration(true)
	if s.rand() < 0.5 {
		s.flipSide = -1
	} else {
		s.flipSide = 1
	}
	s.flip.fire()
	s.flipAt = s.nextFlip(s.t, 1.1)
}

func (s *botSim) nextGaze() (float64, float64) {
	px, py := s.gazeDir[0], s.gazeDir[1]
	if px != 0 || py != 0 {
		p := s.rand()
		if p < 0.66 {
			return -px, -py
		}
		if p < 0.85 {
			return -px, py
		}
		return 0, 0
	}
	corners := [4][2]float64{{1, -1}, {-1, 1}, {-1, -1}, {1, 1}}
	c := corners[int(s.rand()*4)%4]
	return c[0], c[1]
}

func b2f(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

func (s *botSim) update(dt float64) {
	dt = math.Min(dt, 0.05)
	if dt <= 0 {
		return
	}
	s.t += dt
	t := s.t
	p := &s.pose

	if s.tr < 1 {
		s.tr = math.Min(1, s.tr+dt/s.trDuration)
		e := rgEaseSine(s.tr)
		isDefaultLike := s.state == BotStateDefault || s.state == BotStateUnread
		targets := [3]float64{b2f(isDefaultLike), b2f(s.state == BotStateWorking), b2f(s.state == BotStateSleeping)}
		for i := range 3 {
			p.w[i] = s.wFrom[i] + (targets[i]-s.wFrom[i])*e
		}
	}
	wd, ww, ws := p.w[0], p.w[1], p.w[2]

	restPitch := 5*rgDeg*ww - 16*rgDeg*ws
	restRoll := 6 * rgDeg * ws
	restY := 3.0 * ws
	restLookY := 1.0 * ws

	if (s.state == BotStateDefault || s.state == BotStateUnread || s.state == BotStateWorking) && t >= s.gazeAt {
		gx, gy := s.nextGaze()
		switch s.state {
		case BotStateWorking:
			if gx == 0 && gy == 0 {
				gx = 1
				if s.rand() < 0.5 {
					gx = -1
				}
				gy = -0.5
				if s.rand() < 0.5 {
					gy = 0.5
				}
			}
		case BotStateDefault, BotStateUnread:
			if (gx != 0 || gy != 0) && s.rand() < 0.50 {
				gx, gy = 0, 0
			}
		}
		s.gazeDir = [2]float64{gx, gy}
		reach := 0.84 + s.rand()*0.16
		amp := s.turnK
		switch s.state {
		case BotStateWorking:
			amp *= 0.9
			s.gazeAt = t + 1.2 + s.rand()*1.4
		case BotStateUnread:
			amp *= 0.45
			s.gazeAt = t + 3.0 + s.rand()*3.0
		default:
			amp *= 0.45
			s.gazeAt = t + 8.0 + s.rand()*7.0
		}
		s.yawW.aim(gx * rgGazeYaw * reach * amp)
		s.pitchW.aim(gy * rgGazePitch * reach * amp)
		s.rollW.aim(gx * rgGazeRoll * reach * amp)
	}

	s.yawW.update(t, dt)
	s.pitchW.update(t, dt)
	s.rollW.update(t, dt)
	s.lookXW.update(t, dt)
	s.lookYW.update(t, dt)

	s.baseYaw = rgApproach(s.baseYaw, s.yawW.value, 5, dt)
	basePitch := restPitch + s.pitchW.value
	baseRoll := restRoll + s.rollW.value
	baseY := restY
	baseLookX := s.lookXW.value
	baseLookY := restLookY + s.lookYW.value

	var spin, hopY, pitchAdd, rollAdd, blinkClose, lookXAdd, lookYAdd, laugh float64
	sx, sy := 1.0, 1.0

	// Blinks
	if t >= s.blinkAt && !s.blink.active() && wd+ww > 0.5 {
		s.blink.fire()
		s.blinkAgain = !s.blinkAgain && s.rand() < 0.18
		switch {
		case s.blinkAgain:
			s.blinkAt = t + 0.28
		case s.state == BotStateWorking:
			s.blinkAt = t + 1.6 + s.rand()*2.2
		case s.state == BotStateDefault:
			s.blinkAt = t + 4.5 + s.rand()*4.0
		default:
			s.blinkAt = t + 2.2 + s.rand()*2.6
		}
	}
	s.blink.update(dt)
	if s.blink.active() {
		blinkClose = math.Sin(math.Pi * s.blink.p)
	}

	// Eye darts
	if t >= s.dartAt && !s.dart.active() && wd+ww > 0.5 {
		s.dart.fire()
		switch s.state {
		case BotStateWorking:
			s.dartX = (s.rand()*2 - 1) * 4.2
			s.dartY = (s.rand()*2 - 1) * 1.8
			s.dart.duration = 0.22 + s.rand()*0.38
			s.dartAt = t + 0.9 + s.rand()*1.6
		case BotStateDefault:
			s.dartX = (s.rand()*2 - 1) * 2.2
			s.dartY = (s.rand()*2 - 1) * 1.2
			s.dart.duration = 0.25 + s.rand()*0.35
			s.dartAt = t + 5.0 + s.rand()*6.0
		default:
			s.dartX = (s.rand()*2 - 1) * 4
			s.dartY = (s.rand()*2 - 1) * 2
			s.dart.duration = 0.25 + s.rand()*0.45
			s.dartAt = t + 1.2 + s.rand()*2.6
		}
	}
	s.dart.update(dt)
	if s.dart.active() {
		q := s.dart.p
		hold := 1.0
		if q < 0.15 {
			hold = q / 0.15
		} else if q > 0.8 {
			hold = (1 - q) / 0.2
		}
		lookXAdd += s.dartX * hold * (wd + ww)
		lookYAdd += s.dartY * hold * (wd + ww)
	}

	// Unread / waiting: periodic attention bounce (no 360° spin).
	if s.state == BotStateUnread && t >= s.unreadHopAt && !s.unreadHop.active() && !s.flip.active() {
		s.unreadSide = -s.unreadSide
		s.unreadHop.fire()
		s.unreadHopAt = t + 2.2 + s.rand()*1.2
	}
	s.unreadHop.update(dt)
	if s.unreadHop.active() {
		q := s.unreadHop.p
		// 0..0.16 crouch, 0.16..0.68 gentle hop, 0.68..1.0 landing settle
		switch {
		case q < 0.16:
			u := q / 0.16
			land := math.Sin(math.Pi * u * 0.5)
			sx += 0.10 * land
			sy -= 0.12 * land
		case q < 0.68:
			a := (q - 0.16) / 0.52
			arc := math.Sin(math.Pi * a)
			hopY -= 17.0 * arc
			sx -= 0.05 * arc
			sy += 0.07 * arc
			rollAdd += s.unreadSide * 5.0 * rgDeg * arc
			pitchAdd += 6 * rgDeg * arc
		default:
			u := (q - 0.68) / 0.32
			land := rgSquashPulse(u)
			sx += 0.12 * land
			sy -= 0.14 * land
		}
	}

	// Idle flip / poke (only triggers automatically in default state when jumpEvery > 0).
	if s.state == BotStateDefault && s.jumpEvery > 0 && t >= s.flipAt && !s.flip.active() {
		s.flipPoked = false
		s.flip.duration = rgFlipDuration(false)
		if s.rand() < 0.5 {
			s.flipSide = -1
		} else {
			s.flipSide = 1
		}
		s.flip.fire()
		s.flipAt = s.nextFlip(t, 1)
	}
	s.flip.update(dt)
	if s.flip.active() {
		preS := rgFlipPre(s.flipPoked)
		a := (s.flip.p*s.flip.duration - preS) / rgJumpTime
		q := math.Max(0, math.Min(1, a))
		arc := math.Sin(math.Pi * q)
		spin += rgTau * rgJumpSpin * rgEaseInOut(q)
		hopY -= rgJumpHeight * arc
		tl := (a - 1) * rgJumpTime
		sqT := rgJumpSquashTime
		if s.flipPoked {
			sqT = rgJumpClickSquash
		}
		peakT := rgSquashPeakPulse * sqT
		rise := tl - peakT - rgJumpGroundTime
		var depth float64
		switch {
		case tl <= peakT:
			depth = rgSquashPulse(tl / sqT)
		case rise <= 0:
			depth = rgGroundShape((tl - peakT) / rgJumpGroundTime)
		default:
			depth = rgRisePulse(rise / rgJumpRiseTime)
		}
		var land float64
		switch {
		case a < 0:
			u := math.Max(0, 1+(a*rgJumpTime)/preS)
			if s.flipPoked {
				land = u * u * (3 - 2*u)
			} else {
				land = rgHopSquash(u - 1)
			}
		case tl > 0:
			land = depth
		case a < 0.2:
			land = rgHopSquash(a)
		}
		land *= rgJumpSquash
		sx += 0.16*land - 0.06*arc*rgJumpStretch
		sy += -0.18*land + 0.09*arc*rgJumpStretch
		rollAdd += s.flipSide * rgJumpLean * rgDeg * arc
		laugh = math.Max(laugh, arc)
	}

	// Sleeping nod
	if s.state == BotStateSleeping && t >= s.nodAt && !s.nod.active() {
		s.nod.fire()
		s.nodAt = t + 4 + s.rand()*4
	}
	s.nod.update(dt)
	if s.nod.active() {
		q := s.nod.p
		var dip float64
		if q < 0.72 {
			dip = rgEaseInOut(q / 0.72)
		} else {
			dip = 1 - rgEaseInOut((q-0.72)/0.28)
		}
		pitchAdd -= 13 * rgDeg * dip * ws
	}

	// Breathing & bob
	s.breathPhase += dt / (3.6 + 1.2*ws)
	breath := math.Sin(s.breathPhase * rgTau)
	p.breath = breath
	sx += breath * (0.008 + 0.014*ws)
	sy += breath * (0.012 + 0.02*ws)
	bobAmp := 1.4
	switch s.state {
	case BotStateDefault:
		bobAmp = 0.5
	case BotStateUnread:
		bobAmp = 1.2
	}
	bob := math.Sin(t*rgTau/3.4) * bobAmp * (1 - ws)

	// Compose & jelly spring
	p.yaw = s.baseYaw + spin
	dyaw := math.Mod(math.Mod(s.baseYaw-s.prevYaw+math.Pi, rgTau)+rgTau, rgTau) - math.Pi
	s.prevYaw = s.baseYaw
	rate := math.Abs(dyaw) / dt
	leadTarget := math.Max(-2.2, math.Min(2.2, (dyaw/dt)*2.4))
	s.gazeLead = rgApproach(s.gazeLead, leadTarget, 9, dt)
	jellyTarget := math.Min(0.22, 0.055*rate)
	const omega, zeta = 16.0, 0.45
	s.jellyV += (omega*omega*(jellyTarget-s.jelly) - 2*zeta*omega*s.jellyV) * dt
	s.jelly += s.jellyV * dt
	jelly := math.Max(-0.08, math.Min(0.28, s.jelly)) * 0.6
	sx *= 1 + jelly
	sy *= 1 - 0.55*jelly

	p.pitch = basePitch + pitchAdd
	p.roll = baseRoll + rollAdd
	p.x = 0
	p.y = baseY + hopY + bob
	p.sx = sx
	p.sy = sy
	p.eyeOpen = 1
	p.laugh = rgApproach(p.laugh, laugh, 30, dt)
	p.blinkL = blinkClose
	p.blinkR = blinkClose
	p.lookX = baseLookX + lookXAdd + s.gazeLead
	p.lookY = baseLookY + lookYAdd
}

func restBotPose(state BotAvatarState) botPose {
	p := botPose{sx: 1, sy: 1, eyeOpen: 1}
	switch state {
	case BotStateWorking:
		p.pitch = 5 * rgDeg
		p.w = [3]float64{0, 1, 0}
	case BotStateSleeping:
		p.pitch = -16 * rgDeg
		p.roll = 6 * rgDeg
		p.y = 3
		p.lookY = 1
		p.w = [3]float64{0, 0, 1}
	default:
		p.w = [3]float64{1, 0, 0}
	}
	return p
}

// ── Flat 3D Extruded Renderer (draw.ts shading: "flat") ──

const (
	rgSlices    = 17
	rgHalfDepth = 15.0
	rgCap       = 0.9
	rgFaceR     = 30.0
	rgEyeGap    = 25.0
	rgEyeRX     = 6.3
	rgEyeSteps  = 8
)

func rgProfile(z, capScale float64) float64 {
	return capScale + (1-capScale)*math.Sqrt(math.Max(0, 1-z*z))
}

func rgFloor(v float64) float64 {
	if math.Abs(v) < 0.22 {
		if v < 0 {
			return -0.22
		}
		return 0.22
	}
	return v
}

type rgSpherePt struct {
	x, y, sx, sy, z float64
}

func rgOnSphere(x, y, yaw, pitch float64) rgSpherePt {
	lon := math.Asin(math.Max(-1, math.Min(1, x/rgFaceR))) + yaw
	lat := math.Asin(math.Max(-1, math.Min(1, -y/rgFaceR))) + pitch
	cl := math.Cos(lat)
	return rgSpherePt{
		x:  rgFaceR * math.Sin(lon) * cl,
		y:  -rgFaceR * math.Sin(lat),
		sx: math.Cos(lon),
		sy: cl,
		z:  math.Cos(lon) * cl,
	}
}

// The animation moves the geometry, not the far-to-near shading.
type botSlicePalette struct {
	body   ui.Color
	shadow float64
	colors [rgSlices]ui.Color
}

func (p *botSlicePalette) forBody(bodyColor ui.Color, shadow float64) *[rgSlices]ui.Color {
	if p.body == bodyColor && p.shadow == shadow && shadow > 0 {
		return &p.colors
	}
	p.body, p.shadow = bodyColor, shadow
	fh, fs, fl := shadeHSL(bodyColor, -0.3*shadow, 0.05*shadow)
	nh, ns, nl := shadeHSL(bodyColor, -0.12*shadow, 0.03*shadow)
	nearColor := hslToColor(nh, ns, nl)
	sliceColors := &p.colors
	for j := range rgSlices {
		t := float64(j) / float64(rgSlices-1)
		switch {
		case j == rgSlices-1:
			sliceColors[j] = bodyColor
		case t > 0.6:
			sliceColors[j] = nearColor
		default:
			u := t / 0.6
			sliceColors[j] = hslToColor(fh+(nh-fh)*u, fs+(ns-fs)*u, fl+(nl-fl)*u)
		}
	}

	return sliceColors
}

// A stationary front-facing body has identical outlines at equal depths
// in front of and behind the center. Keep one set on the mounted avatar,
// preserving all 17 fill operations and their antialiased edges.
type botRestPaths struct {
	shape string
	rect  ui.Rect
	paths [rgSlices/2 + 1]ui.Path
}

func drawRuneglowFlat(pt *ui.Painter, r ui.Rect, sim *botSim, pose botPose, shape string, bodyColor, ink ui.Color, face BotAvatarFace, depth, shadow float64) {
	ensureParsedShapes()
	preset, ok := runeglowPresets[shape]
	if !ok {
		shape = "clover"
		preset = runeglowPresets[shape]
	}
	bodyPath := parsedBodies[shape]
	if len(bodyPath) == 0 {
		return
	}

	box := float64(min(r.W, r.H))
	S := box / 100.0
	halfDepth := rgHalfDepth * depth
	capScale := 1 - (1-rgCap)*0.5
	sliceColors := sim.palette.forBody(bodyColor, shadow)
	cy0, sy0 := math.Cos(pose.yaw), math.Sin(pose.yaw)
	cp0, sp0 := math.Cos(pose.pitch), math.Sin(pose.pitch)
	facing := cy0 * cp0
	cy, cp := rgFloor(cy0), rgFloor(cp0)

	cr, sr := math.Cos(pose.roll), math.Sin(pose.roll)
	kx, ky := pose.sx*S, pose.sy*S
	lift := 50 * (1 - pose.sy) * S
	cx := float64(r.X) + float64(r.W)/2
	cyCenter := float64(r.Y) + float64(r.H)/2
	body := affine2D{
		cr * kx, sr * kx, -sr * ky, cr * ky,
		cx + pose.x*S - sr*lift,
		cyCenter + pose.y*S + cr*lift,
	}

	order := 1
	if facing < 0 {
		order = -1
	}

	// FillPath builds an atlas mask even if the entire path is outside
	// the clip. Test control bounds only near a clip edge; the box alone
	// cannot cull an avatar as a hop or antenna can extend beyond it.
	v := pt.Visible()
	margin := 2 / pt.Scale()
	checkClip := r.X < v.X || r.Y < v.Y || r.X+r.W > v.X+v.W || r.Y+r.H > v.Y+v.H
	var frontMat affine2D
	front := &sim.scratch
	drawSolid := func(ps parsedShape, hd float64, rest *botRestPaths) bool {
		for j := range rgSlices {
			k := j
			if order < 0 {
				k = rgSlices - 1 - j
			}
			z := -1 + 2*float64(k)/float64(rgSlices-1)
			sc := rgProfile(z, capScale)
			m0, m1, m3 := cy*sc, sy0*sp0*sc, cp*sc
			e := z*sy0*hd - 50*m0
			fo := -z*cy*sp0*hd - 50*m1 - 50*m3
			frontMat = mulAffine(body, affine2D{m0, m1, 0, m3, e, fo})
			if rest != nil {
				front = &rest.paths[min(j, rgSlices-1-j)]
			}
			if rest == nil || j <= rgSlices/2 && (rest.rect != r || rest.shape != shape) {
				buildTransformedPath(front, ps, frontMat)
			}
			if checkClip {
				b := front.Bounds()
				if b.X+b.W+margin < v.X || b.Y+b.H+margin < v.Y || b.X-margin > v.X+v.W || b.Y-margin > v.Y+v.H {
					if j == rgSlices-1 {
						return false
					}
					continue
				}
			}
			pt.FillPath(front, sliceColors[j])
		}
		return true // the cap is visible
	}

	// Thin parts (antennae) drawn first behind body.
	for _, part := range parsedParts[shape] {
		drawSolid(part, halfDepth*0.4, nil)
	}
	rest := sim.rest
	if rest != nil && pose != restBotPose(BotStateDefault) {
		rest = nil
	}
	capVisible := drawSolid(bodyPath, halfDepth, rest)
	if rest != nil {
		rest.rect, rest.shape = r, shape
	}

	// Face on the front cap.
	if !capVisible || face == BotFaceNone || facing <= -0.2 {
		return
	}
	// The last body slice is the front cap in either draw order. Keep it
	// intact for clipping while preparing the face's separate paths.
	faceMat := mulAffine(body, affine2D{
		preset.FaceScale, 0, 0, preset.FaceScale,
		preset.FaceX - 50, preset.FaceY - 50,
	})
	faceScaleScreen := math.Hypot(faceMat[0], faceMat[1])

	features := buildRuneglowFace(&sim.features, pose, face, ink, faceMat, faceScaleScreen)
	if features.count == 0 {
		return
	}
	if box*float64(pt.Scale()) <= 2048 && features.inside(bodyPath, frontMat, pt.Scale()) {
		features.draw(pt)
	} else {
		pt.ClipPath(front, func() { features.draw(pt) })
	}
}

type botFeature struct {
	path  *ui.Path
	width float32
	color ui.Color
}

type botFeatures struct {
	paths [3]botFeature
	count int
}

func (f *botFeatures) draw(pt *ui.Painter) {
	for _, feature := range f.paths[:f.count] {
		if feature.width == 0 {
			pt.FillPath(feature.path, feature.color)
		} else {
			pt.StrokePath(feature.path, feature.width, feature.color)
		}
	}
}

// inside proves that clipping cannot affect the face. Each flattened curve
// stays in the convex hull of its controls. If that hull misses the padded
// face box, replacing the curve by its chord preserves winding throughout
// the box. This also handles holes and overlapping subpaths; checking just
// the corners against the outline would not.
func (f *botFeatures) inside(body parsedShape, m affine2D, scale float32) bool {
	x0, y0 := float32(math.MaxFloat32), float32(math.MaxFloat32)
	x1, y1 := -x0, -y0
	sum0, sum1, diff0, diff1 := x0, x1, x0, x1
	for _, feature := range f.paths[:f.count] {
		r := feature.path.Bounds()
		half := feature.width / 2
		x0, y0 = min(x0, r.X-half), min(y0, r.Y-half)
		x1, y1 = max(x1, r.X+r.W+half), max(y1, r.Y+r.H+half)
		// Project the round stroke and its control box onto both diagonals.
		d := half * math.Sqrt2
		sum0, sum1 = min(sum0, r.X+r.Y-d), max(sum1, r.X+r.W+r.Y+r.H+d)
		diff0, diff1 = min(diff0, r.X-r.Y-r.H-d), max(diff1, r.X+r.W-r.Y+d)
	}
	// Leave room for quarter-pixel path snapping, antialiasing and linear
	// sampling of both masks. Fall back outside ordinary device coordinates.
	if !(scale > 0 && max(-x0, -y0, x1, y1)*scale < 65536) {
		return false
	}
	pad := 3.5 / scale
	x0, y0, x1, y1 = x0-pad, y0-pad, x1+pad, y1+pad
	sum0, sum1, diff0, diff1 = sum0-2*pad, sum1+2*pad, diff0-2*pad, diff1+2*pad
	// Cast from a point in the first feature, inside all four intervals.
	origin := f.paths[0].path.Bounds()
	x, y := origin.X, origin.Y
	var ax, ay, sx, sy float32
	winding := 0
	for _, s := range body {
		bx, by := m.pt(s.x, s.y)
		switch s.kind {
		case opMove:
			sx, sy, ax, ay = bx, by, bx, by
			continue
		case opClose:
			bx, by = sx, sy
		}
		cx, cy, dx, dy := ax, ay, bx, by
		if s.kind == opCube {
			cx, cy = m.pt(s.x1, s.y1)
			dx, dy = m.pt(s.x2, s.y2)
		}
		if max(ay, by, cy, dy) >= y0 && min(ay, by, cy, dy) <= y1 && max(ax, bx, cx, dx) >= x0 {
			// A quarter circle's control box reaches its center. Also test
			// the two diagonal axes before falling back to a mask.
			if min(ax, bx, cx, dx) <= x1 &&
				max(ax+ay, bx+by, cx+cy, dx+dy) >= sum0 && min(ax+ay, bx+by, cx+cy, dx+dy) <= sum1 &&
				max(ax-ay, bx-by, cx-cy, dx-dy) >= diff0 && min(ax-ay, bx-by, cx-cy, dx-dy) <= diff1 {
				return false
			}
			if (ay > y) != (by > y) {
				cross := (bx-ax)*(y-ay) - (by-ay)*(x-ax)
				if by > ay && cross > 0 {
					winding++
				} else if by < ay && cross < 0 {
					winding--
				}
			}
		}
		ax, ay = bx, by
	}
	return winding != 0
}

func buildRuneglowFace(paths *[3]ui.Path, pose botPose, face BotAvatarFace, ink ui.Color, faceMat affine2D, faceScaleScreen float64) botFeatures {
	var features botFeatures
	wd, ww, ws := pose.w[0], pose.w[1], pose.w[2]
	ey := 1.0
	if face == BotFaceMouth {
		ey = -3.5
	}
	half := rgEyeGap / 2

	past := func(v, d float64) float64 {
		av := math.Abs(v)
		if av <= d {
			return 0
		}
		if v < 0 {
			return -(av - d) / (1 - d)
		}
		return (av - d) / (1 - d)
	}
	clamp1 := func(v float64) float64 { return math.Max(-1, math.Min(1, v)) }
	up := past(clamp1(-pose.pitch/0.26-pose.lookY/7), 0.34)
	aside := math.Abs(past(clamp1(pose.lookX/4.5), 0.4))
	tall := math.Max(0.3, 1+0.55*up-0.1*aside)
	wide := 1 - 0.05*up + 0.12*aside
	open := wd + ww*(1-pose.laugh)
	laugh := ww * pose.laugh
	lift := math.Max(0, -pose.y) / 26
	sag := 0.5 + 0.5*pose.breath

	for _, side := range [2]float64{-1, 1} {
		lid := pose.blinkR
		if side < 0 {
			lid = pose.blinkL
		}
		e := math.Max(0, math.Min(1, pose.eyeOpen*(1-lid)))
		kOpen, kShut := open*e, open*(1-e)
		x0 := kOpen*0.01 + kShut*5.4 + laugh*6.2 + ws*6
		y0 := kOpen*1.1*tall + kShut*0.6 + laugh*(2.2-lift*1.5) + ws*(-1.4+sag)
		cy := kOpen*-3.3*tall + kShut*0.6 + laugh*(-11.4-4*lift) + ws*(5.4+2*sag)
		w := kOpen*rgEyeRX*2*wide + kShut*2.8 + laugh*4.4 + ws*4
		dx := pose.lookX * (kOpen + 0.5*(kShut+laugh))
		dy := pose.lookY * (kOpen + 0.5*kShut)

		q := rgOnSphere(side*half+dx, ey+dy, pose.yaw, pose.pitch)
		if q.z <= 0.02 {
			continue
		}
		alpha := float32(math.Min(1, q.z*5))
		sx, sy := math.Max(0.02, q.sx), math.Max(0.02, q.sy)
		em := mulAffine(faceMat, affine2D{sx, 0, 0, sy, q.x, q.y})

		scratch := paths[features.count].Reset().Cap(ui.RoundCap).Join(ui.RoundJoin)
		px, py := em.pt(-x0, y0)
		scratch.MoveTo(px, py)
		for step := 1; step <= rgEyeSteps; step++ {
			t := float64(step) / float64(rgEyeSteps)
			mt := 1 - t
			ex := mt*mt*(-x0) + t*t*x0
			eyPt := (mt*mt+t*t)*y0 + 2*mt*t*cy
			px, py = em.pt(ex, eyPt)
			scratch.LineTo(px, py)
		}
		strokeW := float32(w * faceScaleScreen * math.Sqrt(sx*sy))
		if strokeW < 1 {
			strokeW = 1
		}
		features.paths[features.count] = botFeature{scratch, strokeW, ink.Alpha(alpha)}
		features.count++
	}

	if face == BotFaceMouth {
		mx := pose.lookX * 0.35
		kd := (0.6 + 0.4*wd) * (1 + 0.06*pose.breath)
		kw := (0.6 + 0.4*ww) * (1 + (0.25*math.Max(0, -pose.y))/26)
		r := 2.7 * ws * (1 + 0.25*pose.breath)
		blend := func(d, w, s float64) float64 { return wd*d + ww*w + ws*s }
		hw := blend(6.5*kd, 9.5*kw, r)
		t0 := blend(1.9, 0, 0)
		a := blend(2.0/3.0, 2.0/3.0, 0)
		yt := blend(3.53*kd, 1.6*kw, (-4*r)/3)
		ab := blend(2.0/3.0, 0, 0)
		yb := blend(3.53*kd, 17.3*kw, (4*r)/3)
		my := blend(12.5, 11.6, 15.5)

		q := rgOnSphere(mx, my, pose.yaw, pose.pitch)
		if q.z > 0.02 && hw > 0.05 {
			alpha := float32(math.Min(1, q.z*5))
			sx, sy := math.Max(0.02, q.sx), math.Max(0.02, q.sy)
			mm := mulAffine(faceMat, affine2D{sx, 0, 0, sy, q.x, q.y})
			mSin, mCos := math.Sin(0.684), math.Cos(0.684)
			nx, ny := t0*mSin, t0*mCos
			ltx, lty := -hw+nx, -ny
			rtx, rty := hw-nx, -ny
			lbx, lby := -hw-nx, ny
			rbx, rby := hw+nx, ny
			cx := (4.0 / 3.0) * t0 * mCos
			cy := (4.0 / 3.0) * t0 * mSin

			scratch := paths[features.count].Reset()
			x0, y0 := mm.pt(ltx, lty)
			scratch.MoveTo(x0, y0)
			c1x, c1y := mm.pt(-hw+a*hw, yt-t0)
			c2x, c2y := mm.pt(hw-a*hw, yt-t0)
			ex, eyPt := mm.pt(rtx, rty)
			scratch.CubeTo(c1x, c1y, c2x, c2y, ex, eyPt)
			c1x, c1y = mm.pt(rtx+cx, rty-cy)
			c2x, c2y = mm.pt(rbx+cx, rby-cy)
			ex, eyPt = mm.pt(rbx, rby)
			scratch.CubeTo(c1x, c1y, c2x, c2y, ex, eyPt)
			c1x, c1y = mm.pt(hw-ab*hw, yb+t0)
			c2x, c2y = mm.pt(-hw+ab*hw, yb+t0)
			ex, eyPt = mm.pt(lbx, lby)
			scratch.CubeTo(c1x, c1y, c2x, c2y, ex, eyPt)
			c1x, c1y = mm.pt(lbx-cx, lby-cy)
			c2x, c2y = mm.pt(ltx-cx, lty-cy)
			ex, eyPt = mm.pt(ltx, lty)
			scratch.CubeTo(c1x, c1y, c2x, c2y, ex, eyPt)
			scratch.Close()
			features.paths[features.count] = botFeature{scratch, 0, ink.Alpha(alpha)}
			features.count++
		}
	}
	return features
}

type botSimKey struct {
	shape string
	color string
	seed  uint32
}

func hashAvatarSeed(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// BotAvatarCustom renders a customizable Runeglow Flat animated bot avatar.
func BotAvatarCustom(c *ui.Context, opts BotAvatarOptions) ui.Element {
	return botAvatarCustom(c, opts, false)
}

func botAvatarCustom(c *ui.Context, opts BotAvatarOptions, animateOnHover bool) ui.Element {
	shape := opts.Shape
	preset, ok := runeglowPresets[shape]
	if !ok {
		shape = "clover"
		preset = runeglowPresets[shape]
	}
	size := opts.Size
	if size <= 0 {
		size = 32
	}
	depth := float64(opts.Depth)
	if depth <= 0 {
		depth = 0.65
	}
	shadow := float64(opts.Shadow)
	if shadow <= 0 {
		shadow = 0.35
	}
	speed := float64(opts.Speed)
	if speed <= 0 {
		speed = 1.0
	}
	face := opts.Face
	if face == BotFaceDefault {
		face = preset.Face
	}
	state := opts.State
	if state == "" {
		state = BotStateDefault
	}
	bodyColor := resolveRuneglowColor(shape, opts.Color)
	ink := runeglowAutoInk(bodyColor)
	if strings.HasPrefix(strings.TrimSpace(opts.Ink), "#") {
		ink = ui.Hex(strings.TrimSpace(opts.Ink))
	}
	seed := opts.Seed
	if seed == 0 {
		seed = hashAvatarSeed(shape + "|" + opts.Color)
	}

	box := ui.Box(c).Size(size, size).Shrink(0)
	sim := ui.Local(box, botSimKey{shape: shape, color: opts.Color, seed: seed}, func() botSim {
		return *newBotSim(seed, state)
	})
	turnK := float64(opts.Turn)
	if turnK <= 0 {
		turnK = 1.0
		if size <= 24 {
			turnK = 0.45
		}
	}
	sim.setTurn(turnK)
	sim.setJumpEvery(float64(opts.JumpEvery))
	sim.setState(state, false)

	if opts.Interactive {
		box.Cursor(ui.CursorPointer).OnClick(func() {
			sim.poke()
		})
	}

	fps := ActivityFrameRate(c)
	paused := opts.Paused || fps == 0 || animateOnHover && !box.Hovered()
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		var pose botPose
		if paused {
			sim.lastNow = time.Time{}
			pose = restBotPose(state)
			// Scrolling past an avatar once should not allocate cached paths.
			if state == BotStateDefault && sim.rest == nil {
				if sim.lastRest == r {
					sim.rest = &botRestPaths{}
				}
				sim.lastRest = r
			}
		} else if visible := visibleMotionRect(pt, r); visible.W <= 0 || visible.H <= 0 {
			// A hop or antenna can still cross the clip edge. Paint the last
			// pose without keeping the entire window ticking offscreen.
			sim.lastNow = time.Time{}
			pose = sim.pose
		} else {
			now := pt.Now()
			if !sim.lastNow.IsZero() {
				dt := now.Sub(sim.lastNow).Seconds() * speed
				if dt > 0 {
					sim.update(dt)
				}
			}
			sim.lastNow = now
			pose = sim.pose
			pt.AnimationFrameRate(fps)
		}
		drawRuneglowFlat(pt, r, sim, pose, shape, bodyColor, ink, face, depth, shadow)
	})
	return box
}
