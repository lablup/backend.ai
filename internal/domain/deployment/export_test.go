package deployment_test

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func asError(err error, target **errcode.Error) bool { return errors.As(err, target) }
