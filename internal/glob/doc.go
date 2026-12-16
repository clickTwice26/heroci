// Package glob matches slash-separated paths against patterns such as
// "src/**/*.go", and lists the files of a directory that match.
//
// One segment of a pattern works like path.Match ("*", "?", "[a-z]").
// A segment of exactly "**" matches any number of directories, none
// included. Patterns are always relative and use "/" on every platform.
package glob
