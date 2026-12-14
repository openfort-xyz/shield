package userrepo

import (
	"github.com/openfort-xyz/shield/internal/core/domain/user"
)

type parser struct {
}

func newParser() *parser {
	return &parser{}
}

func (p *parser) toDomain(u *User) *user.User {
	return &user.User{
		ID:        u.ID,
		ProjectID: u.ProjectID,
	}
}
