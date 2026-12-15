package document

import "strconv"

const MaxDocuments = 20

func ParseID(value string) (uint, bool) {
	id, err := strconv.ParseUint(value, 10, strconv.IntSize)
	return uint(id), err == nil && id > 0 && strconv.FormatUint(id, 10) == value
}
