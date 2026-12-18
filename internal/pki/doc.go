// Package pki is the controller's small certificate authority for hero
// agents (PLAN §4.2). The controller signs a short-lived client
// certificate for each agent, and its own server certificate; both sides
// trust only this CA, so neither needs a public certificate.
//
// Keys are ECDSA P-256. Files are written atomically, private keys 0600.
package pki
