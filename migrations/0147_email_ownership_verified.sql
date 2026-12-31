-- Whether the user owns its email address, apart from `users.email_verified`, which the login
-- needs. A share offered to an email address is accepted and rejected only when both are true.
-- Every existing user gets true: what its IdP said about the address was not kept.

-- +goose Up

ALTER TABLE public.users ADD COLUMN email_ownership_verified boolean DEFAULT true NOT NULL;
