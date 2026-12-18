// Package proxy moves traffic between a deploy's two slots by updating a
// reverse proxy: Caddy through its admin API, nginx, HAProxy and Traefik
// through a file heroci owns.
//
// A Router only ever replaces the whole list of backends, so calling it
// again with the same list changes nothing: a deploy that crashed half way
// can always route again.
package proxy
