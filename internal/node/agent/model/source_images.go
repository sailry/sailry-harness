package model

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"

	"charm.land/fantasy"
	"github.com/MoeForge/moego/base64"
)

// Defer base64 expansion of generated images until the final request buffer
// is sized. Replayed and overridden image URLs keep their original strings.
type sourceImageURL struct {
	value string
	file  *fantasy.FilePart
}

func responseImage(file fantasy.FilePart, inline bool) any {
	if inline && len(file.Data) >= 32<<10 {
		return sourceImageURL{file: &file}
	}
	return dataURL(file)
}

func (u sourceImageURL) inlineSize() int {
	if u.file == nil {
		return 0
	}
	return base64.StdEncoding.EncodedLen(len(u.file.Data))
}

func (u *sourceImageURL) UnmarshalJSON(data []byte) error {
	*u = sourceImageURL{}
	return json.Unmarshal(data, &u.value)
}

// Fall back to the ordinary URL when adapting a nonstandard input shape.
func (u sourceImageURL) MarshalJSONTo(e *jsontext.Encoder) error {
	if u.file != nil {
		return e.WriteToken(jsontext.String(dataURL(*u.file)))
	}
	return e.WriteToken(jsontext.String(u.value))
}

type responseImages []responseImageSlot

type responseImageSlot struct {
	offset int
	data   []byte
}

func (images *responseImages) write(out *bytes.Buffer, items []sourceResponseItem) error {
	start := out.Len()
	// Record offsets from the JSON encoder, never by searching user text.
	// It still owns field order, MIME escaping and all non-media strings.
	m := jsonv2.MarshalToFunc(func(e *jsontext.Encoder, u sourceImageURL) error {
		if u.file == nil {
			return u.MarshalJSONTo(e)
		}
		if err := e.WriteToken(jsontext.String("data:" + u.file.MediaType + ";base64,")); err != nil {
			return err
		}
		*images = append(*images, responseImageSlot{offset: start + int(e.OutputOffset()) - 1, data: u.file.Data})
		return nil
	})
	return jsonv2.MarshalWrite(out, items, json.DefaultOptionsV1(), jsontext.EscapeForHTML(false), jsonv2.WithMarshalers(m))
}

func (images responseImages) finish(raw []byte) ([]byte, error) {
	if len(images) == 0 {
		return raw, nil
	}
	size, last := len(raw), 0
	for _, image := range images {
		if image.offset <= last || image.offset >= len(raw) || raw[image.offset] != '"' {
			return nil, errors.New("invalid encoded image offset")
		}
		size += base64.StdEncoding.EncodedLen(len(image.data))
		last = image.offset
	}

	// The caller owns raw. Expand from the end so the JSON that has yet to
	// move never overlaps a base64 write. Escaped fields can exceed our estimate.
	var result []byte
	if cap(raw) >= size {
		result = raw[:size]
	} else {
		result = make([]byte, size)
	}
	from, to := len(raw), size
	for i := len(images) - 1; i >= 0; i-- {
		image := images[i]
		to -= from - image.offset
		copy(result[to:], raw[image.offset:from])
		from = image.offset
		to -= base64.StdEncoding.EncodedLen(len(image.data))
		base64.StdEncoding.Encode(result[to:], image.data)
	}
	copy(result[:to], raw[:from])
	return result, nil
}
