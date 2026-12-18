package loginservice

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// labels are the optional `settings` keys of the input labels of a credential form.
type labels struct {
	UsernameLabel string `json:"username_label"`
	PasswordLabel string `json:"password_label"`
}

// listed returns the instances the login screen shows: the instance and its kind are enabled and
// the method is a credential or a redirect form. The order is that of the instances.
func (f *Flow) listed(ctx context.Context, op errcode.Operation) ([]listedOption, error) {
	rows, err := f.d.Store.Instances(ctx)
	if err != nil {
		return nil, internal(op, err)
	}
	out := make([]listedOption, 0, len(rows))
	for _, inst := range rows {
		if !inst.Enabled || !f.usable(inst) {
			continue
		}
		m, err := f.method(inst)
		if err != nil {
			slog.WarnContext(ctx, "an instance is left out of the login options", "slug", inst.Slug, "error", err)
			continue
		}
		form, err := authplugin.FormOf(m)
		if err != nil {
			slog.WarnContext(ctx, "an instance is left out of the login options", "slug", inst.Slug, "error", err)
			continue
		}
		opt := login.Option{Slug: inst.Slug, Name: inst.Name}
		switch form {
		case authplugin.FormCredential:
			var l labels
			if err := json.Unmarshal(inst.Settings.JSON(), &l); err != nil {
				slog.WarnContext(ctx, "the labels of an instance are not read", "slug", inst.Slug, "error", err)
			}
			opt.UsernameLabel, opt.PasswordLabel = nonEmpty(l.UsernameLabel), nonEmpty(l.PasswordLabel)
		case authplugin.FormRedirect:
			opt.Redirect = true
		case authplugin.FormRequest:
			continue
		}
		out = append(out, listedOption{option: opt, inst: inst})
	}
	return out, nil
}

// listedOption is an option of the login screen with the instance it comes from.
type listedOption struct {
	option login.Option
	inst   login.Instance
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// LoginOptions lists the login methods an anonymous caller may use, in the order of the instances.
func (f *Flow) LoginOptions(ctx context.Context) ([]login.Option, error) {
	listed, err := f.listed(ctx, errcode.Read)
	if err != nil {
		return nil, err
	}
	options := make([]login.Option, len(listed))
	for i, l := range listed {
		options[i] = l.option
	}
	return options, nil
}

// Discover returns the slug of the first instance whose domain list holds the domain of the
// email address, and nil when none does. It reads no user, so the answer does not depend on
// whether one exists.
func (f *Flow) Discover(ctx context.Context, email string) (*string, error) {
	domain, ok := login.EmailDomain(email)
	if !ok {
		return nil, nil
	}
	listed, err := f.listed(ctx, errcode.Read)
	if err != nil {
		return nil, err
	}
	for _, l := range listed {
		if l.inst.MatchesDomain(domain) {
			slug := l.inst.Slug
			return &slug, nil
		}
	}
	return nil, nil
}
