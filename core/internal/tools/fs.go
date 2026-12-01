package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type ReadFileTool struct{}

func (t ReadFileTool) Describe() Definition {
	return Definition{
		Name:        "fs.read_file",
		Description: "Read the full contents of a local file.",
		Parameters: []Parameter{
			{
				Name:        "path",
				Type:        "string",
				Description: "Caminho para o arquivo.",
				Required:    true,
			},
		},
	}
}

func (t ReadFileTool) Execute(ctx context.Context, req Request) (Result, error) {
	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressStarted, Message: "Lendo arquivo..."}
	}

	pathVal, ok := req.Args["path"]
	if !ok {
		return Result{Success: false, Error: "missing required argument: path"}, fmt.Errorf("missing path argument")
	}
	path, ok := pathVal.(string)
	if !ok {
		return Result{Success: false, Error: "argument 'path' must be a string"}, fmt.Errorf("invalid path type")
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return Result{Success: false, Error: fmt.Sprintf("failed to read file: %v", err)}, err
	}

	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressFinished, Percent: 100, Message: "Read complete"}
	}

	return Result{
		Success: true,
		Output:  string(content),
	}, nil
}

type WriteFileTool struct{}

func (t WriteFileTool) Describe() Definition {
	return Definition{
		Name:        "fs.write_file",
		Description: "Write to or overwrite a local file.",
		Permissions: []string{"fs.write"},
		Parameters: []Parameter{
			{
				Name:        "path",
				Type:        "string",
				Description: "Caminho do arquivo de destino.",
				Required:    true,
			},
			{
				Name:        "content",
				Type:        "string",
				Description: "Content to write to the file.",
				Required:    true,
			},
		},
	}
}

func (t WriteFileTool) Execute(ctx context.Context, req Request) (Result, error) {
	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressStarted, Message: "Escrevendo arquivo..."}
	}

	pathVal, ok := req.Args["path"]
	if !ok {
		return Result{Success: false, Error: "missing required argument: path"}, fmt.Errorf("missing path argument")
	}
	path, ok := pathVal.(string)
	if !ok {
		return Result{Success: false, Error: "argument 'path' must be a string"}, fmt.Errorf("invalid path type")
	}

	contentVal, ok := req.Args["content"]
	if !ok {
		return Result{Success: false, Error: "missing required argument: content"}, fmt.Errorf("missing content argument")
	}
	content, ok := contentVal.(string)
	if !ok {
		return Result{Success: false, Error: "argument 'content' must be a string"}, fmt.Errorf("invalid content type")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return Result{Success: false, Error: fmt.Sprintf("failed to create directories: %v", err)}, err
	}

	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return Result{Success: false, Error: fmt.Sprintf("failed to write file: %v", err)}, err
	}

	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressFinished, Percent: 100, Message: "Write complete"}
	}

	return Result{
		Success: true,
		Output:  "File written successfully",
	}, nil
}

type ListDirTool struct{}

func (t ListDirTool) Describe() Definition {
	return Definition{
		Name:        "fs.list_dir",
		Description: "List the contents of a directory.",
		Parameters: []Parameter{
			{
				Name:        "path",
				Type:        "string",
				Description: "Directory path. Defaults to the current directory.",
				Required:    false,
			},
		},
	}
}

func (t ListDirTool) Execute(ctx context.Context, req Request) (Result, error) {
	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressStarted, Message: "Listing directory…"}
	}

	path := "."
	if pathVal, ok := req.Args["path"]; ok {
		if p, ok := pathVal.(string); ok {
			path = p
		}
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return Result{Success: false, Error: fmt.Sprintf("failed to list directory: %v", err)}, err
	}

	var list []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			name += "/"
		}
		list = append(list, name)
	}

	if req.Progress != nil {
		req.Progress <- ProgressUpdate{State: ProgressFinished, Percent: 100, Message: "Directory listing complete"}
	}

	return Result{
		Success: true,
		Output:  list,
	}, nil
}
