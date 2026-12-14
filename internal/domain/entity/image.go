package entity

// ImageKind is the entity kind of an image.
type ImageKind struct{}

// Type returns "image".
func (ImageKind) Type() Type { return "image" }

// ImageID identifies an image.
type ImageID = ID[ImageKind]
