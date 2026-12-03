package main

import (
	"testing"

	"github.com/calypr/funnel/api/config"
	"google.golang.org/protobuf/types/known/structpb"
)

func storageWithPlaceholder(t *testing.T) *config.Kubernetes {
	t.Helper()
	pv, err := structpb.NewStruct(map[string]any{
		"metadata": map[string]any{"name": "s3files-{{.TaskId}}"},
		"spec": map[string]any{
			"csi": map[string]any{
				"driver":       "efs.csi.aws.com",
				"volumeHandle": s3FilesFilesystemIDPlaceholder,
			},
			"mountOptions": []any{"fsid=" + s3FilesFilesystemIDPlaceholder},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &config.Kubernetes{Storage: &config.KubernetesStorage{PersistentVolumeTemplates: []*structpb.Struct{pv}}}
}

func TestApplyS3FilesFilesystemIDReplaces(t *testing.T) {
	k8s := storageWithPlaceholder(t)
	applyS3FilesFilesystemID(k8s, "fs-123")
	spec := k8s.Storage.PersistentVolumeTemplates[0].Fields["spec"].GetStructValue()
	if got := spec.Fields["csi"].GetStructValue().Fields["volumeHandle"].GetStringValue(); got != "fs-123" {
		t.Fatalf("volumeHandle = %q", got)
	}
	if got := spec.Fields["mountOptions"].GetListValue().Values[0].GetStringValue(); got != "fsid=fs-123" {
		t.Fatalf("mountOptions[0] = %q", got)
	}
}

func TestApplyS3FilesFilesystemIDFallsBackWithoutID(t *testing.T) {
	k8s := storageWithPlaceholder(t)
	applyS3FilesFilesystemID(k8s, "")
	if k8s.Storage != nil {
		t.Fatal("expected Storage to be cleared")
	}
}

func TestApplyS3FilesFilesystemIDKeepsStorageWithoutPlaceholder(t *testing.T) {
	k8s := &config.Kubernetes{Storage: &config.KubernetesStorage{WorkspaceVolume: "workspace"}}
	applyS3FilesFilesystemID(k8s, "")
	if k8s.Storage == nil {
		t.Fatal("Storage should be kept when it does not use the placeholder")
	}
}
