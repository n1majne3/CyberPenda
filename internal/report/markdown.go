package report

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	xhtml "golang.org/x/net/html"

	"pentest/internal/finding"
)

const (
	maxEmbeddedImageBytes  = finding.MaxManagedImageBytes
	maxEmbeddedImagePixels = finding.MaxManagedImagePixels
)

var markdownRenderer = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		extension.Footnote,
		highlighting.NewHighlighting(highlighting.WithStyle("github")),
	),
)

func markdownFragment(markdown string) (template.HTML, error) {
	if markdown == "" {
		return "", nil
	}
	var output bytes.Buffer
	if err := markdownRenderer.Convert([]byte(markdown), &output); err != nil {
		return "", err
	}
	return sanitizeMarkdownFragment(output.String())
}

func sanitizeMarkdownFragment(rendered string) (template.HTML, error) {
	document, err := xhtml.Parse(strings.NewReader(rendered))
	if err != nil {
		return "", err
	}
	var body *xhtml.Node
	var findBody func(*xhtml.Node)
	findBody = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode && node.Data == "body" {
			body = node
			return
		}
		for child := node.FirstChild; child != nil && body == nil; child = child.NextSibling {
			findBody(child)
		}
	}
	findBody(document)
	if body == nil {
		return "", nil
	}
	var scrubImages func(*xhtml.Node)
	scrubImages = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode && node.Data == "img" {
			src := ""
			alt := ""
			kept := node.Attr[:0]
			for _, attribute := range node.Attr {
				switch attribute.Key {
				case "src":
					src = attribute.Val
				case "alt":
					alt = attribute.Val
				}
				if attribute.Key != "src" && attribute.Key != "srcset" {
					kept = append(kept, attribute)
				}
			}
			if validEmbeddedImageDataURI(src) {
				kept = append(kept, xhtml.Attribute{Key: "src", Val: src})
			} else if src != "" {
				reason := "external image not embedded: " + src
				if strings.HasPrefix(src, "data:image/") {
					reason = "embedded image not embedded: invalid or oversized image data"
				}
				for index, attribute := range kept {
					if attribute.Key == "alt" {
						kept[index].Val = alt + " (" + reason + ")"
					}
				}
			}
			node.Attr = kept
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			scrubImages(child)
		}
	}
	scrubImages(body)
	var output bytes.Buffer
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		if err := xhtml.Render(&output, child); err != nil {
			return "", err
		}
	}
	return template.HTML(output.String()), nil
}

func validEmbeddedImageDataURI(src string) bool {
	metadata, encoded, found := strings.Cut(src, ",")
	maxEncodedLen := ((maxEmbeddedImageBytes * 4) / 3) + 8
	if !found || len(encoded) > maxEncodedLen*3 {
		return false
	}
	unescaped, err := url.PathUnescape(encoded)
	if err != nil || len(unescaped) > maxEncodedLen {
		return false
	}
	expectedFormat := ""
	switch metadata {
	case "data:image/png;base64":
		expectedFormat = "png"
	case "data:image/jpeg;base64":
		expectedFormat = "jpeg"
	case "data:image/gif;base64":
		expectedFormat = "gif"
	default:
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(unescaped)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(unescaped)
	}
	if err != nil || len(decoded) == 0 || len(decoded) > maxEmbeddedImageBytes {
		return false
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(decoded))
	return err == nil && format == expectedFormat && config.Width > 0 && config.Height > 0 && config.Width <= maxEmbeddedImagePixels/config.Height
}
