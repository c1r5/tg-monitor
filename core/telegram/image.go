package telegram

import (
	"strings"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

// imageSource is the media data the download path needs: the metadata plus the
// identifiers used to build the file location.
type imageSource struct {
	image    *model.Image
	photo    *tg.Photo
	document *tg.Document
	thumb    string
}

// messageImage describes the image carried by media, or nil when media holds no image.
func messageImage(media tg.MessageMediaClass) *model.Image {
	src, ok := messageImageSource(media)
	if !ok {
		return nil
	}
	return src.image
}

func messageImageSource(media tg.MessageMediaClass) (imageSource, bool) {
	switch m := media.(type) {
	case *tg.MessageMediaPhoto:
		if m == nil {
			return imageSource{}, false
		}
		photo, ok := m.Photo.(*tg.Photo)
		if !ok || photo == nil {
			return imageSource{}, false
		}
		image, thumb := photoImage(photo)
		if image == nil {
			return imageSource{}, false
		}
		return imageSource{image: image, photo: photo, thumb: thumb}, true
	case *tg.MessageMediaDocument:
		if m == nil {
			return imageSource{}, false
		}
		doc, ok := m.Document.(*tg.Document)
		if !ok || doc == nil || !strings.HasPrefix(doc.MimeType, "image/") {
			return imageSource{}, false
		}
		return imageSource{image: documentImage(doc), document: doc}, true
	default:
		return imageSource{}, false
	}
}

// photoImage picks the largest listed size and returns its type, which names the
// thumbnail in the download location. PhotoCachedSize stays out because it
// carries the bytes inline and does not identify a downloadable file.
func photoImage(photo *tg.Photo) (*model.Image, string) {
	image := model.Image{MimeType: "image/jpeg"}
	var largest int
	var thumb string
	for _, class := range photo.GetSizes() {
		w, h, size, typ, ok := photoSize(class)
		if !ok || w*h <= largest {
			continue
		}
		largest = w * h
		image.Width = w
		image.Height = h
		image.Size = size
		thumb = typ
	}
	if largest == 0 {
		return nil, ""
	}
	return &image, thumb
}

func photoSize(class tg.PhotoSizeClass) (w, h int, size int64, typ string, ok bool) {
	switch s := class.(type) {
	case *tg.PhotoSize:
		if s == nil {
			return 0, 0, 0, "", false
		}
		return s.W, s.H, int64(s.Size), s.Type, true
	case *tg.PhotoSizeProgressive:
		if s == nil || len(s.Sizes) == 0 {
			return 0, 0, 0, "", false
		}
		return s.W, s.H, int64(s.Sizes[len(s.Sizes)-1]), s.Type, true
	default:
		return 0, 0, 0, "", false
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
