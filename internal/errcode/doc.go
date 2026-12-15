// Package errcode defines the stable error codes that heroci shows to users.
//
// Every error a user can see carries a code such as HERO-E1003. Codes never
// change meaning once released, so they can be searched for, documented, and
// explained by `hero explain` or by an AI agent through the docs.
//
// A code is added to the table in codes.go together with a short title and a
// help text that says how to fix the problem. Tests make sure every code is
// well formed, unique and documented.
package errcode
