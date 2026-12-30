package migration

import (
	"cmp"
	"strings"
)

// compareVersions orders two valid versions by the rules of Semantic
// Versioning. It never fails: the template contract already checked both.
func compareVersions(left, right string) int {
	leftCore, leftPre, _ := strings.Cut(left, "-")
	rightCore, rightPre, _ := strings.Cut(right, "-")
	leftParts, rightParts := strings.Split(leftCore, "."), strings.Split(rightCore, ".")
	for index := range min(len(leftParts), len(rightParts)) {
		if order := compareNumbers(leftParts[index], rightParts[index]); order != 0 {
			return order
		}
	}
	switch {
	case leftPre == rightPre:
		return 0
	case leftPre == "":
		return 1
	case rightPre == "":
		return -1
	}
	leftParts, rightParts = strings.Split(leftPre, "."), strings.Split(rightPre, ".")
	for index := range min(len(leftParts), len(rightParts)) {
		if order := compareIdentifiers(leftParts[index], rightParts[index]); order != 0 {
			return order
		}
	}
	return cmp.Compare(len(leftParts), len(rightParts))
}

func compareIdentifiers(left, right string) int {
	leftNumber, rightNumber := numeric(left), numeric(right)
	switch {
	case leftNumber && rightNumber:
		return compareNumbers(left, right)
	case leftNumber:
		return -1
	case rightNumber:
		return 1
	}
	return cmp.Compare(left, right)
}

func numeric(value string) bool {
	return value != "" && strings.Trim(value, "0123456789") == ""
}

// compareNumbers compares decimal numbers of any length.
func compareNumbers(left, right string) int {
	left, right = strings.TrimLeft(left, "0"), strings.TrimLeft(right, "0")
	return cmp.Or(cmp.Compare(len(left), len(right)), cmp.Compare(left, right))
}

// breakingVersion reports whether a higher version may break a deployment.
func breakingVersion(from, to string) bool {
	left, right := strings.SplitN(from, ".", 3), strings.SplitN(to, ".", 3)
	if len(left) < 2 || len(right) < 2 {
		return true
	}
	if compareNumbers(left[0], right[0]) != 0 {
		return true
	}
	return compareNumbers(left[0], "0") == 0 && compareNumbers(left[1], right[1]) != 0
}
