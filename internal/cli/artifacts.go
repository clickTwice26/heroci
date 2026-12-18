package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
)

// runArtifacts is `hero artifacts <run>`: list a run's artifacts, or
// download one job's with --job.
func runArtifacts(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("artifacts")
	remote := addRemoteFlags(fs)
	job := fs.String("job", "", "download this job's artifacts (default: list them)")
	out := fs.String("out", "", "with --job: directory to unpack into (default artifacts-<run>)")
	tarFile := fs.String("tar", "", "with --job: save the .tar.gz to this file instead of unpacking it")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	id, err := parseRunID(args)
	if err != nil {
		return err
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if *job == "" {
		return listArtifacts(ctx, app, client, id, remote.json)
	}
	dir := firstNonEmpty(*out, "artifacts-"+strconv.FormatInt(id, 10))
	return downloadArtifacts(ctx, app, client, server.ArtifactsParams{ID: id, Job: *job}, dir, *tarFile)
}

func listArtifacts(ctx context.Context, app *App, client *rpc.Client, id int64, asJSON bool) error {
	var infos []artifacts.Info
	if err := client.Call(ctx, "artifacts.list", server.ArtifactsParams{ID: id}, &infos); err != nil {
		return err
	}
	if asJSON {
		return writeJSON(app, infos)
	}
	if len(infos) == 0 {
		fmt.Fprintf(app.Stdout, "run %d kept no artifacts\n", id)
		return nil
	}
	for _, info := range infos {
		fmt.Fprintf(app.Stdout, "%-24s %10d bytes  until %s  %v\n", info.Job, info.Size, info.Expires.Format("2006-01-02"), info.Paths)
	}
	fmt.Fprintf(app.Stdout, "\nDownload with: hero artifacts %d --job <job>\n", id)
	return nil
}

// downloadArtifacts saves the archive to a temporary file first, so an
// interrupted download never leaves half the files unpacked.
func downloadArtifacts(ctx context.Context, app *App, client *rpc.Client, p server.ArtifactsParams, dir, tarFile string) error {
	tmpDir := filepath.Dir(firstNonEmpty(tarFile, filepath.Join(dir, "x")))
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return errcode.Wrap(errcode.Usage, err, "create %s", tmpDir)
	}
	tmp, err := os.CreateTemp(tmpDir, ".hero-download-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	var info artifacts.Info
	err = client.Stream(ctx, "artifacts.get", p, func(raw json.RawMessage) error {
		var chunk server.ArtifactChunk
		if err := json.Unmarshal(raw, &chunk); err != nil {
			return errcode.Wrap(errcode.Protocol, err, "decode artifact chunk")
		}
		data, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil {
			return errcode.Wrap(errcode.Protocol, err, "decode artifact chunk")
		}
		_, err = tmp.Write(data)
		return err
	}, &info)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	if tarFile != "" {
		if err := os.Rename(tmp.Name(), tarFile); err != nil {
			return err
		}
		fmt.Fprintf(app.Stderr, "saved %s's artifacts to %s\n", p.Job, tarFile)
		return nil
	}
	f, err := os.Open(tmp.Name())
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := archive.Unpack(f, dir); err != nil {
		return err
	}
	fmt.Fprintf(app.Stderr, "unpacked %s's artifacts (%v) into %s\n", p.Job, info.Paths, dir)
	return nil
}
