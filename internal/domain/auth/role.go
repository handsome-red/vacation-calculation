package auth

import "fmt"

const (
	RoleAdmin     = "admin"
	RoleManager   = "manager"
	RoleEmployee  = "employee"
	validRoles    = RoleEmployee // все роли кроме superadmin (он в отдельном поле)
)

var validRoleSet = map[string]bool{
	RoleAdmin:   true,
	RoleManager: true,
	RoleEmployee: true,
}

type Role struct {
	value string
}

func NewRole(s string) (Role, error) {
	if s == "" {
		return Role{}, fmt.Errorf("role is required")
	}
	s = trim(s)
	if !validRoleSet[s] {
		return Role{}, fmt.Errorf("invalid role %q", s)
	}
	return Role{value: s}, nil
}

func (r Role) IsValid() bool {
	return validRoleSet[r.value]
}

func (r Role) Value() string {
	return r.value
}