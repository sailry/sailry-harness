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
	size := len(raw)
	for _, image := range images {
		size += base64.StdEncoding.EncodedLen(len(image.data))
	}
	result := make([]byte, 0, size)
	last := 0
	for _, image := range images {
		if image.offset <= last || image.offset >= len(raw) || raw[image.offset] != '"' {
			return nil, errors.New("invalid encoded image offset")
		}
		result = append(result, raw[last:image.offset]...)
		result = base64.StdEncoding.AppendEncode(result, image.data)
		last = image.offset
	}
	return append(result, raw[last:]...), nil
}
