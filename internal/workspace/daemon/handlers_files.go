package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// files.<Method> (F6.1): List and Read are served by the local host's Files,
// whose every path goes through Admit (the daemon's folder registry); Write
// is a stub that answers remote.protocol {detail: "not implemented"} until
// F6.2 fills it. The rest of the Files methods join here as their phases land.

type filesRelParams struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

type filesWriteParams struct {
	Root     string `json:"root"`
	Rel      string `json:"rel"`
	Text     string `json:"text"`
	Expected string `json:"expected"`
}

func (c *conn) filesHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodFilesList:  c.filesList,
		wire.MethodFilesRead:  c.filesRead,
		wire.MethodFilesWrite: c.filesWrite,
	}
}

func (c *conn) filesList(ctx context.Context, params json.RawMessage) (any, error) {
	var p filesRelParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Files().List(ctx, p.Root, p.Rel)
}

func (c *conn) filesRead(ctx context.Context, params json.RawMessage) (any, error) {
	var p filesRelParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Files().Read(ctx, p.Root, p.Rel)
}

func (c *conn) filesWrite(ctx context.Context, params json.RawMessage) (any, error) {
	var p filesWriteParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.d.host.Files().Write(ctx, p.Root, p.Rel, p.Text, p.Expected)
}
