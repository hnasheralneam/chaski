package store

import "encoding/json"

// Attachment is a file the user sent or a tool returned. Its bytes live in the blob folder under SHA256. A file the
// user sent also keeps the original upload on disk at Path. Images are shown to the model; other files are only named,
// at Path.
type Attachment struct {
	SHA256 string `json:"sha256"`
	Mime   string `json:"mime"`
	Name   string `json:"name,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Path   string `json:"path,omitempty"`
}

func (a Attachment) IsImage() bool { return a.Width > 0 }

func imagesOf(list []Attachment) []Attachment {
	var out []Attachment
	for _, a := range list {
		if a.IsImage() {
			out = append(out, a)
		}
	}
	return out
}

type wirePart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *wireImageURL `json:"image_url,omitempty"`
}

type wireImageURL struct {
	URL string `json:"url"`
}

// MarshalJSON writes content as plain text, or as parts once ImageURLs is filled in for a message with images.
func (m WireMessage) MarshalJSON() ([]byte, error) {
	type plain WireMessage
	// Some gateways refuse a tool message without content, which a silent command produces.
	if m.Role == "tool" && m.Content == "" && len(m.ImageURLs) == 0 {
		m.Content = "(no output)"
	}
	if len(m.ImageURLs) == 0 {
		return json.Marshal(plain(m))
	}
	var parts []wirePart
	if m.Content != "" {
		parts = append(parts, wirePart{Type: "text", Text: m.Content})
	}
	for _, u := range m.ImageURLs {
		parts = append(parts, wirePart{Type: "image_url", ImageURL: &wireImageURL{URL: u}})
	}
	return json.Marshal(struct {
		plain
		Content []wirePart `json:"content"`
	}{plain(m), parts})
}
