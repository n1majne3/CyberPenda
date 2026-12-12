package report

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	xhtml "golang.org/x/net/html"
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
			if strings.HasPrefix(src, "data:image/png;base64,") || strings.HasPrefix(src, "data:image/jpeg;base64,") || strings.HasPrefix(src, "data:image/gif;base64,") {
				kept = append(kept, xhtml.Attribute{Key: "src", Val: src})
			} else if src != "" {
				for index, attribute := range kept {
					if attribute.Key == "alt" {
						kept[index].Val = alt + " (external image not embedded: " + src + ")"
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
