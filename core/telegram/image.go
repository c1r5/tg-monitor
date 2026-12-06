package telegram

import (
	"strings"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

// messageImage describes the image carried by media, or nil when media holds no image.
func messageImage(media tg.MessageMediaClass) *model.Image {
	switch m := media.(type) {
	case *tg.MessageMediaPhoto:
		if m == nil {
			return nil
		}
		photo, ok := m.Photo.(*tg.Photo)
		if !ok || photo == nil {
			return nil
		}
		return photoImage(photo)
	case *tg.MessageMediaDocument:
		if m == nil {
			return nil
		}
		doc, ok := m.Document.(*tg.Document)
		if !ok || doc == nil || !strings.HasPrefix(doc.MimeType, "image/") {
			return nil
		}
		return documentImage(doc)
	default:
		return nil
	}
}

// photoImage picks the largest listed size. PhotoCachedSize stays out because it
// carries the bytes inline and does not identify a downloadable file.
func photoImage(photo *tg.Photo) *model.Image {
	image := model.Image{MimeType: "image/jpeg"}
	var largest int
	for _, class := range photo.GetSizes() {
		w, h, size, ok := photoSize(class)
		if !ok || w*h <= largest {
			continue
		}
		largest = w * h
		image.Width = w
		image.Height = h
		image.Size = size
	}
	if largest == 0 {
		return nil
	}
	return &image
}

func photoSize(class tg.PhotoSizeClass) (w, h int, size int64, ok bool) {
	switch s := class.(type) {
	case *tg.PhotoSize:
		if s == nil {
			return 0, 0, 0, false
		}
		return s.W, s.H, int64(s.Size), true
	case *tg.PhotoSizeProgressive:
		if s == nil || len(s.Sizes) == 0 {
			return 0, 0, 0, false
		}
		return s.W, s.H, int64(s.Sizes[len(s.Sizes)-1]), true
	default:
		return 0, 0, 0, false
	}
}

func documentImage(doc *tg.Document) *model.Image {
	image := model.Image{MimeType: doc.MimeType, Size: doc.Size}
	for _, class := range doc.Attributes {
		switch attr := class.(type) {
		case *tg.DocumentAttributeFilename:
			image.FileName = attr.FileName
		case *tg.DocumentAttributeImageSize:
			image.Width = attr.W
			image.Height = attr.H
		}
	}
	return &image
}
