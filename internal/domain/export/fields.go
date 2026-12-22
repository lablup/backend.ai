package export

import "fmt"

// Field is a column of the export of items of type T: its name is the string value, and Cell is
// the cell of an item.
type Field[T any] interface {
	~string
	Cell(item T) string
}

// Fields are the columns of an export in the order of the header. It is a Table.
type Fields[T any, F Field[T]] []F

// Header is the name of each column.
func (fs Fields[T, F]) Header() []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = string(f)
	}
	return out
}

// Row is the cells of an item.
func (fs Fields[T, F]) Row(item T) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.Cell(item)
	}
	return out
}

// Check returns an error when there is no column or a column is named twice.
func (fs Fields[T, F]) Check() error {
	if len(fs) == 0 {
		return fmt.Errorf("an export needs at least one field")
	}
	seen := make(map[F]bool, len(fs))
	for _, f := range fs {
		if seen[f] {
			return fmt.Errorf("the export field %s is named twice", string(f))
		}
		seen[f] = true
	}
	return nil
}
