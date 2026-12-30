package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// imageResolvers is the part of the Resolver the Image resolvers read: its Ops and its node
// loaders.
type imageResolvers struct {
	// Images runs the operations of the image and its aliases.
	Images imageapi.Ops
}

// UseImages sets the Ops of the image.
func (r *Resolver) UseImages(ops imageapi.Ops) { r.Images = ops }

func (*imageResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[imageTypeName] = dataloadgen.NewLoader(r.imageNodes, opts...)
	nodes[imageAliasTypeName] = dataloadgen.NewLoader(r.imageAliasNodes, opts...)
}

// imageTypeName is the GraphQL type name of an image, the type name of its Relay id.
const imageTypeName = "Image"

// imageAliasTypeName is the GraphQL type name of an image alias. Its Relay id is the pair of
// the image and the alias.
const imageAliasTypeName = "ImageAlias"

func imageID(id uuid.UUID) entity.ImageID { return entity.NewID[entity.ImageKind](id) }

func imageIDs(ids []uuid.UUID) []entity.ImageID {
	out := make([]entity.ImageID, len(ids))
	for i, id := range ids {
		out[i] = imageID(id)
	}
	return out
}

func namespaceIDs(ids []uuid.UUID) []entity.ContainerRegistryNamespaceID {
	out := make([]entity.ContainerRegistryNamespaceID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.ContainerRegistryNamespaceKind](id)
	}
	return out
}

func imageNode(img image.Image) *gen.Image {
	out := &gen.Image{
		ID:             compat.EncodeID(imageTypeName, img.ID),
		EntityID:       img.ID.UUID(),
		Name:           img.Name,
		RegistryHost:   img.RegistryHost,
		Project:        img.Project,
		Image:          img.Image,
		Tag:            img.Tag,
		Architecture:   img.Architecture,
		ConfigDigest:   img.ConfigDigest,
		SizeBytes:      img.SizeBytes,
		IsLocal:        img.IsLocal,
		Type:           gen.ImageType(strings.ToUpper(string(img.Type))),
		Accelerators:   nonNilStrings(img.Accelerators),
		Labels:         make([]*gen.ImageLabel, len(img.Labels)),
		LabelOverrides: make([]*gen.ImageLabelOverride, len(img.LabelOverrides)),
		ResourceLimits: make([]*gen.ImageResourceLimit, len(img.ResourceLimits)),
		Customized:     img.Customized,
		Entrypoint:     img.Entrypoint,
		Cmd:            img.Cmd,
		NamespaceID:    img.NamespaceID.UUID(),
		State:          gen.ImageState(strings.ToUpper(string(img.State))),
		LastUsedAt:     img.LastUsedAt,
		CreatedAt:      img.CreatedAt,
		UpdatedAt:      img.UpdatedAt,
	}
	for i, l := range img.Labels {
		out.Labels[i] = &gen.ImageLabel{Key: l.Key, Value: l.Value}
	}
	for i, o := range img.LabelOverrides {
		out.LabelOverrides[i] = &gen.ImageLabelOverride{Key: o.Key, Value: o.Value}
	}
	for i, l := range img.ResourceLimits {
		out.ResourceLimits[i] = &gen.ImageResourceLimit{SlotName: l.SlotName, Min: l.Min, Max: l.Max}
	}
	if img.CreatorID != nil {
		id := img.CreatorID.UUID()
		out.CreatorID = &id
	}
	if img.DesiredState != lifecycle.NoRequest {
		s := gen.ImageDesiredState(strings.ToUpper(string(img.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func nonNilStrings(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func imagePage(res query.Result[image.Image]) *gen.ImagePage {
	out := &gen.ImagePage{Items: make([]*gen.Image, 0, len(res.Items)), TotalCount: res.Total}
	for _, img := range res.Items {
		out.Items = append(out.Items, imageNode(img))
	}
	return out
}

func imagePayload(res query.Partial[entity.ImageID, image.Image]) *gen.PartialBulkImagePayload {
	out := &gen.PartialBulkImagePayload{
		Successes: make([]*gen.Image, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, img := range res.Successes {
		out.Successes = append(out.Successes, imageNode(img))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: imageapi.FailureMessage(f.Err)})
	}
	return out
}

func aliasPairID(a image.Alias) string {
	return compat.EncodePairID(imageAliasTypeName, a.ImageID.UUID(), a.ID.UUID())
}

func aliasNode(a image.Alias) *gen.ImageAlias {
	return &gen.ImageAlias{ID: aliasPairID(a), FieldID: a.ID.UUID(), ImageID: a.ImageID.UUID(), Alias: a.Alias}
}

func aliasPage(res query.Result[image.Alias]) *gen.ImageAliasPage {
	out := &gen.ImageAliasPage{Items: make([]*gen.ImageAlias, 0, len(res.Items)), TotalCount: res.Total}
	for _, a := range res.Items {
		out.Items = append(out.Items, aliasNode(a))
	}
	return out
}

// imageUpdateInput converts an update input. A field left out or sent as null stays as it is.
func imageUpdateInput(in gen.UpdateImageInput) image.UpdateInput {
	var out image.UpdateInput
	if in.Type != nil {
		out.Type = patch.Set(image.Type(strings.ToLower(string(*in.Type))))
	}
	if in.LabelOverrides != nil {
		list := make([]image.LabelOverride, len(in.LabelOverrides))
		for i, o := range in.LabelOverrides {
			list[i] = image.LabelOverride{Key: o.Key, Value: o.Value}
		}
		out.LabelOverrides = patch.Set(list)
	}
	if in.ResourceLimits != nil {
		list := make([]image.ResourceLimit, len(in.ResourceLimits))
		for i, l := range in.ResourceLimits {
			list[i] = image.ResourceLimit{SlotName: l.SlotName, Min: l.Min, Max: l.Max}
		}
		out.ResourceLimits = patch.Set(list)
	}
	return out
}

// imageOrders converts the order keys. The input validation guarantees one field per key.
func imageOrders(keys []*gen.ImageOrderBy) []query.Order[image.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[image.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field image.OrderField
			dir   *gen.OrderDirection
		}{
			{image.OrderCreatedAt, k.CreatedAt}, {image.OrderUpdatedAt, k.UpdatedAt}, {image.OrderName, k.Name},
			{image.OrderImage, k.Image}, {image.OrderRegistryHost, k.RegistryHost},
			{image.OrderArchitecture, k.Architecture}, {image.OrderLastUsedAt, k.LastUsedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[image.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// imageFields are the conditions on the fields of the entity the three filters share.
type imageFields struct {
	EntityID, NamespaceID, CreatorID                                                  *gen.UUIDFilter
	Name, RegistryHost, Project, Image, Tag, Architecture, ConfigDigest, Accelerators *gen.StringFilter
	IsLocal, Customized                                                               *bool
	Type                                                                              *gen.ImageTypeEnumFilter
	DesiredState                                                                      *gen.ImageDesiredStateEnumFilter
	State                                                                             *gen.ImageStateEnumFilter
	LastUsedAt, CreatedAt, UpdatedAt                                                  *gen.DateTimeFilter
}

func baseImageFilter(f imageFields) image.Filter {
	out := image.Filter{
		EntityID: uuidFilter(f.EntityID), NamespaceID: uuidFilter(f.NamespaceID), CreatorID: uuidFilter(f.CreatorID),
		IsLocal: f.IsLocal, Customized: f.Customized,
		Name: stringFilter(f.Name), RegistryHost: stringFilter(f.RegistryHost), Project: stringFilter(f.Project),
		Image: stringFilter(f.Image), Tag: stringFilter(f.Tag), Architecture: stringFilter(f.Architecture),
		ConfigDigest: stringFilter(f.ConfigDigest), Accelerators: stringFilter(f.Accelerators),
		LastUsedAt: timeFilter(f.LastUsedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if s := f.Type; s != nil {
		out.Type = enumFilter[gen.ImageType, image.Type](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ImageState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ImageDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

// topImageFilter converts the fields and the relation conditions both top-level filters share.
func topImageFilter(f imageFields, aliases *gen.ImageAliasRelationFilter, labels *gen.EntityLabelRelationFilter) image.Filter {
	out := baseImageFilter(f)
	out.Aliases = aliasRelation(aliases)
	out.Labels = entityLabelRelationFilter(labels)
	return out
}

func adminImageFilter(f gen.AdminImageFilter) image.Filter {
	out := topImageFilter(imageFields{
		EntityID: f.EntityID, NamespaceID: f.NamespaceID, CreatorID: f.CreatorID, Name: f.Name, RegistryHost: f.RegistryHost,
		Project: f.Project, Image: f.Image, Tag: f.Tag, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest,
		Accelerators: f.Accelerators, IsLocal: f.IsLocal, Customized: f.Customized, Type: f.Type, DesiredState: f.DesiredState,
		State: f.State, LastUsedAt: f.LastUsedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	for _, m := range []struct {
		dst *[]image.Filter
		src []*gen.AdminImageFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = adminImageFilter(*n)
		}
		*m.dst = list
	}
	return out
}

func scopedImageFilter(f gen.ScopedImageFilter) image.Filter {
	out := topImageFilter(imageFields{
		EntityID: f.EntityID, NamespaceID: f.NamespaceID, CreatorID: f.CreatorID, Name: f.Name, RegistryHost: f.RegistryHost,
		Project: f.Project, Image: f.Image, Tag: f.Tag, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest,
		Accelerators: f.Accelerators, IsLocal: f.IsLocal, Customized: f.Customized, Type: f.Type, DesiredState: f.DesiredState,
		State: f.State, LastUsedAt: f.LastUsedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}, f.Aliases, f.Labels)
	for _, m := range []struct {
		dst *[]image.Filter
		src []*gen.ScopedImageFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]image.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = scopedImageFilter(*n)
		}
		*m.dst = list
	}
	return out
}

func plainImageFilter(f gen.ImageFilter) image.Filter {
	return baseImageFilter(imageFields{
		EntityID: f.EntityID, NamespaceID: f.NamespaceID, CreatorID: f.CreatorID, Name: f.Name, RegistryHost: f.RegistryHost,
		Project: f.Project, Image: f.Image, Tag: f.Tag, Architecture: f.Architecture, ConfigDigest: f.ConfigDigest,
		Accelerators: f.Accelerators, IsLocal: f.IsLocal, Customized: f.Customized, Type: f.Type, DesiredState: f.DesiredState,
		State: f.State, LastUsedAt: f.LastUsedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
}

func aliasFilter(f *gen.ImageAliasFilter) image.AliasFilter {
	return image.AliasFilter{FieldID: uuidFilter(f.FieldID), Alias: stringFilter(f.Alias)}
}

func aliasRelation(f *gen.ImageAliasRelationFilter) *image.AliasRelationFilter {
	if f == nil {
		return nil
	}
	out := &image.AliasRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **image.AliasFilter
		src *gen.ImageAliasFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := aliasFilter(m.src)
		*m.dst = &c
	}
	return out
}

// imageSearchInput converts the arguments every image search takes.
func imageSearchInput(ctx context.Context, orderBy []*gen.ImageOrderBy, limit, offset *int) (image.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return image.SearchInput{}, err
	}
	in := image.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = imageOrders(orderBy)
	}
	return in, nil
}

// imageGroups returns the group fields a request sets, in the fixed order of the fields.
func imageGroups(g *gen.ImageGroupBy) ([]query.Group[image.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[image.GroupField]
	for _, e := range []struct {
		field image.GroupField
		set   bool
		empty *bool
	}{
		{image.GroupType, g.Type != nil, includeEmpty(g.Type)},
		{image.GroupArchitecture, g.Architecture != nil, nil},
		{image.GroupNamespaceID, g.NamespaceID != nil, nil},
		{image.GroupState, g.State != nil, includeEmpty(g.State)},
	} {
		if !e.set {
			continue
		}
		if e.empty != nil && *e.empty {
			return nil, imageapi.InvalidFilter(imageapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[image.GroupField]{Field: e.field})
	}
	return out, nil
}

func includeEmpty(g *gen.EnumGroup) *bool {
	if g == nil {
		return nil
	}
	return g.IncludeEmpty
}

func imageAggregateOrders(keys []*gen.ImageAggregateOrderBy) []query.Order[image.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[image.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part image.AggregatePart
			dir  *gen.OrderDirection
		}{
			{image.PartType, k.Type}, {image.PartArchitecture, k.Architecture}, {image.PartNamespaceID, k.NamespaceID},
			{image.PartState, k.State}, {image.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[image.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func imageAggregate(groups []query.Group[image.GroupField], res query.AggregateResult) *gen.ImageAggregate {
	out := &gen.ImageAggregate{
		Total:  &gen.ImageAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ImageAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.ImageAggregateGroup{Key: imageGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// imageGroupKey puts the keys of a group on the fields of the request; a field not in the
// request is null.
func imageGroupKey(groups []query.Group[image.GroupField], keys []query.GroupKey) *gen.ImageGroupKey {
	out := &gen.ImageGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case image.GroupType:
			if k.Text != nil {
				t := gen.ImageType(strings.ToUpper(*k.Text))
				out.Type = &t
			}
		case image.GroupArchitecture:
			out.Architecture = k.Text
		case image.GroupNamespaceID:
			out.NamespaceID = k.UUID
		case image.GroupState:
			if k.Text != nil {
				s := gen.ImageState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		}
	}
	return out
}

// imageNodes is the batch function of the Image loader: it reads the images of keys in one
// bulk get and answers one node per key, in the order of keys. An image that is missing or
// unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) imageNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ImageID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, imageID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Images.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Image, len(res.Successes))
	for _, img := range res.Successes {
		found[img.ID.UUID()] = imageNode(img)
	}
	for i, k := range keys {
		if img, ok := found[k.First]; ok && k.isRow() {
			out[i] = img
		}
	}
	return out, nil
}

// imageAliasNodes is the batch function of the ImageAlias loader: it reads the aliases of the
// pairs of keys with one list of the aliases of their images, and answers one node per key. An
// alias that does not exist, one under an image the caller cannot read, and a key that is not
// of a pair, is a nil node and no error.
func (r *Resolver) imageAliasNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var images []entity.ImageID
	var aliases []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, k := range keys {
		if k.isRow() {
			continue
		}
		if !seen[k.First] {
			seen[k.First] = true
			images = append(images, imageID(k.First))
		}
		aliases = append(aliases, k.Second)
	}
	if len(aliases) == 0 {
		return out, nil
	}
	res, err := r.Images.GetAliases(ctx, image.AliasListInput{
		Images: images,
		Filter: image.AliasFilter{FieldID: &query.UUIDFilter{In: aliases}},
		Page:   query.Page{Limit: new(len(aliases))},
	})
	if err != nil {
		return nil, []error{err}
	}
	found := map[nodeKey]*gen.ImageAlias{}
	for _, list := range res.Successes {
		for _, a := range list.Page.Items {
			found[nodeKey{First: a.ImageID.UUID(), Second: a.ID.UUID()}] = aliasNode(a)
		}
	}
	for i, k := range keys {
		if n, ok := found[k]; ok && !k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// aliasListArgs are the arguments of an `Image.aliases` field.
type aliasListArgs struct {
	Filter image.AliasFilter
	Page   query.Page
	Skip   query.Skip
}

// namespaceImagesArgs are the arguments of a `ContainerRegistryNamespace.images` field.
type namespaceImagesArgs struct{ Input image.SearchInput }

type (
	aliasLists          = listLoader[uuid.UUID, aliasListArgs, *gen.ImageAliasPage]
	namespaceImageLists = listLoader[uuid.UUID, namespaceImagesArgs, *gen.ImagePage]
)

// aliasListRead reads the aliases of the images of parents with one list, one page for each
// image.
func (r *Resolver) aliasListRead(ctx context.Context, parents []uuid.UUID, args aliasListArgs) (listPages[uuid.UUID, *gen.ImageAliasPage], error) {
	res, err := r.Images.ListAliases(ctx, image.AliasListInput{Images: imageIDs(parents), Filter: args.Filter, Page: args.Page, Skip: args.Skip})
	if err != nil {
		return listPages[uuid.UUID, *gen.ImageAliasPage]{}, err
	}
	out := listPages[uuid.UUID, *gen.ImageAliasPage]{Pages: make(map[uuid.UUID]*gen.ImageAliasPage, len(res.Successes)), Failed: make(map[uuid.UUID]error, len(res.Failed))}
	for _, list := range res.Successes {
		out.Pages[list.ImageID.UUID()] = aliasPage(list.Page)
	}
	for _, f := range res.Failed {
		out.Failed[f.ID.UUID()] = f.Err
	}
	return out, nil
}

// namespaceImagesRead reads the images under the namespaces of parents with one list, one
// page for each namespace.
func (r *Resolver) namespaceImagesRead(ctx context.Context, parents []uuid.UUID, args namespaceImagesArgs) (listPages[uuid.UUID, *gen.ImagePage], error) {
	lists, err := r.Images.ListUnderNamespaces(ctx, image.NamespaceListInput{Namespaces: namespaceIDs(parents), SearchInput: args.Input})
	if err != nil {
		return listPages[uuid.UUID, *gen.ImagePage]{}, err
	}
	out := listPages[uuid.UUID, *gen.ImagePage]{Pages: make(map[uuid.UUID]*gen.ImagePage, len(lists))}
	for _, list := range lists {
		out.Pages[list.NamespaceID.UUID()] = imagePage(list.Page)
	}
	return out, nil
}

// imageAliases returns the page of the aliases under one image, through the loader of the
// request.
func (r *Resolver) imageAliases(ctx context.Context, parent uuid.UUID, filter *gen.ImageAliasFilter, limit, offset *int) (*gen.ImageAliasPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	args := aliasListArgs{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		args.Filter = aliasFilter(filter)
	}
	name, err := argsName(struct {
		Filter *gen.ImageAliasFilter
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, args.Skip})
	if err != nil {
		return nil, err
	}
	return r.loadersOf(ctx).imageAliases.load(ctx, parent, name, args)
}

// namespaceImages returns the page of the images under one container registry namespace,
// through the loader of the request.
func (r *Resolver) namespaceImages(ctx context.Context, parent uuid.UUID, filter *gen.ImageFilter, orderBy []*gen.ImageOrderBy, limit, offset *int) (*gen.ImagePage, error) {
	in, err := imageSearchInput(ctx, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	if filter != nil {
		in.Filter = plainImageFilter(*filter)
	}
	name, err := argsName(struct {
		Filter  *gen.ImageFilter
		OrderBy []*gen.ImageOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{filter, orderBy, limit, offset, in.Skip})
	if err != nil {
		return nil, err
	}
	return r.loadersOf(ctx).namespaceImages.load(ctx, parent, name, namespaceImagesArgs{Input: in})
}
