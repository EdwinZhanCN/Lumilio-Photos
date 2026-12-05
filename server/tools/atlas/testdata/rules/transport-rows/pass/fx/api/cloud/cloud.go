package cloud

import "fx/capability"

// Render maps the capability's type.
func Render(item capability.Item) string { return item.Name }
