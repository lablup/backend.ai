package entity

// ImageKind is the entity kind of an image.
type ImageKind struct{}

// Type returns "image".
func (ImageKind) Type() Type { return "image" }

// ImageID identifies an image.
type ImageID = ID[ImageKind]

// ImageAliasKind is the field kind of an alias of an image: a row of image_aliases that an
// image owns and that is deleted with it.
type ImageAliasKind struct{}

// FieldType returns "image_alias".
func (ImageAliasKind) FieldType() Type { return "image_alias" }

// ImageAliasID identifies an alias of an image.
type ImageAliasID = FieldID[ImageAliasKind]
