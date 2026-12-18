package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/errcode"
)

// ArtifactsParams is the parameter of "artifacts.list" and "artifacts.get".
type ArtifactsParams struct {
	ID  int64  `json:"id"`            // run
	Job string `json:"job,omitempty"` // artifacts.get: whose artifacts
}

// ArtifactChunk is one piece of an artifact archive (.tar.gz), sent while
// "artifacts.get" runs. Data is base64, so it fits in a JSON line.
type ArtifactChunk struct {
	Data string `json:"data"`
}

// artifactChunk is the size of the bytes in one ArtifactChunk; base64
// makes it a third bigger, still far below rpc.MaxLine.
const artifactChunk = 256 << 10

func (a *api) handleArtifacts(ctx context.Context, method string, params json.RawMessage, send func(any) error) (any, bool, error) {
	if method != "artifacts.list" && method != "artifacts.get" {
		return nil, false, nil
	}
	var p ArtifactsParams
	if err := decode(params, &p); err != nil {
		return nil, true, err
	}
	if _, err := a.run(ctx, p.ID); err != nil {
		return nil, true, err
	}
	dir := artifacts.RunDir(a.artifactDir, p.ID)
	if method == "artifacts.list" {
		infos, err := artifacts.List(dir)
		if infos == nil {
			infos = []artifacts.Info{}
		}
		return infos, true, err
	}
	info, err := a.sendArtifact(ctx, dir, p.Job, send)
	return info, true, err
}

// sendArtifact streams one job's archive and returns its Info.
func (a *api) sendArtifact(ctx context.Context, dir, job string, send func(any) error) (artifacts.Info, error) {
	rc, info, err := artifacts.Open(dir, job)
	if err != nil {
		return artifacts.Info{}, errcode.Wrap(errcode.Usage, err, "cannot download")
	}
	defer func() { _ = rc.Close() }()
	buf := make([]byte, artifactChunk)
	for ctx.Err() == nil {
		n, err := io.ReadFull(rc, buf)
		if n > 0 {
			if serr := send(ArtifactChunk{Data: base64.StdEncoding.EncodeToString(buf[:n])}); serr != nil {
				return artifacts.Info{}, serr
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return info, nil
		}
		if err != nil {
			return artifacts.Info{}, err
		}
	}
	return artifacts.Info{}, ctx.Err()
}
