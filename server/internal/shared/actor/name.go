package actor

import "fmt"

// NameSQL is the name a student or a colleague reads for the staff member whose
// id is the statement's parameter param: the display name they chose, or their
// full name.
func NameSQL(param int) string {
	return fmt.Sprintf(`(SELECT coalesce(by_whom.display_name, by_whom.full_name) FROM app.users by_whom WHERE by_whom.id = $%d::uuid)`, param)
}
