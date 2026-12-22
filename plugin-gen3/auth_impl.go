package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/calypr/funnel/api/config"
	proto "github.com/calypr/funnel/api/plugin"

	"github.com/calypr/funnel/api/tes"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"google.golang.org/protobuf/types/known/structpb"
)

// logger writes JSON to stderr, which go-plugin forwards to the Funnel host's log.
var logger = hclog.New(&hclog.LoggerOptions{
	Level:      hclog.Info,
	Output:     os.Stderr,
	JSONFormat: true,
})

// s3FilesFilesystemIDPlaceholder is replaced with the user's S3 Files filesystem ID
// in every string of Kubernetes.Storage (for example a CSI PV template's
// spec.csi.volumeHandle). Funnel v0.12+ no longer has a dedicated config field.
const s3FilesFilesystemIDPlaceholder = "__S3FILES_FILESYSTEM_ID__"

type Authorize struct{}

type StorageInfoResponse struct {
	Bucket              string `json:"bucket"`
	Region              string `json:"region"`
	S3FilesFilesystemID string `json:"s3files_filesystem_id"`
}

func errorResponse(code int64, msg string) (*proto.JobResponse, error) {
	// returning `nil` instead of the actual error here, because this response is parsed upstream
	// and a 500 is returned if the error is anything else than `nil`. The actual error code is
	// parsed from `JobResponse.code` instead.
	return &proto.JobResponse{
			Code:    code,
			Message: msg,
		},
		nil
}

func (a Authorize) PluginAction(params map[string]string, headers map[string]*proto.StringList, configuration *config.Config, task *tes.Task, taskType proto.Type) (*proto.JobResponse, error) {
	// only proceed for task creation events. The worker config does not need to be updated for
	// other types of events
	if taskType == proto.Type_GET || taskType == proto.Type_CANCEL {
		return &proto.JobResponse{Code: http.StatusOK, Config: configuration, Task: task}, nil
	}
	if taskType != proto.Type_CREATE {
		return errorResponse(http.StatusBadRequest, fmt.Sprintf("unsupported task type: %v", taskType))
	}

	// get the plugin configuration
	// The OIDC client should be created in Gen3 with:
	// `fence-create client-create --client CLIENT_NAME --grant-types client_credentials`
	S3Url, ok := params["S3Url"]
	if !ok || S3Url == "" {
		return errorResponse(http.StatusBadRequest, "S3Url is required in params")
	}

	// get the user's access token from the headers
	authHeaders, ok := headers["authorization"]
	if !ok || authHeaders == nil || len(authHeaders.Values) == 0 {
		return errorResponse(http.StatusBadRequest, "Authorization header is required")
	}
	authHeader := authHeaders.Values[0]
	if authHeader == "" {
		return errorResponse(http.StatusBadRequest, "Authorization header is required")
	}

	// validate the user's token and extract the user ID
	userJWT := strings.TrimPrefix(authHeader, "Bearer ")
	userJWT = strings.TrimPrefix(userJWT, "bearer ")

	// get the S3 bucket and region for this user
	httpClient := &http.Client{Timeout: 10 * time.Second}
	url := "http://revproxy-service/workflows/storage/setup"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, fmt.Errorf("error creating HTTP request to '%s': %w", url, err).Error())
	}
	req.Header.Add("Authorization", "bearer "+userJWT)
	resp, err := httpClient.Do(req)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, fmt.Errorf("error making HTTP request to '%s': %w", url, err).Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return errorResponse(int64(resp.StatusCode), fmt.Errorf("http error from '%s': status code %d, body: %s", url, resp.StatusCode, string(body)).Error())
	}
	storageInfoResponse := new(StorageInfoResponse)
	err = json.NewDecoder(resp.Body).Decode(storageInfoResponse)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, fmt.Errorf("could not parse '%s' response body: %w", url, err).Error())
	}
	logger.Info("User's storage", "Bucket", storageInfoResponse.Bucket, "Region", storageInfoResponse.Region, "S3FilesFilesystemId", storageInfoResponse.S3FilesFilesystemID)

	// generate and return the worker configuration
	configuration.AmazonS3.Disabled = true
	configuration.GenericS3 = []*config.GenericS3Storage{
		{
			Disabled: false,
			Endpoint: S3Url,
			Key:      "N/A",
			Secret:   "N/A",
			Bucket:   storageInfoResponse.Bucket,
			Region:   storageInfoResponse.Region,
			MountedRead: &config.S3MountedRead{
				Volume: "workspace",
			},
			MountedWrite: &config.S3MountedWrite{
				Volume:               "workspace",
				SkipPublicationCheck: true,
			},
		},
	}
	applyS3FilesFilesystemID(configuration.Kubernetes, storageInfoResponse.S3FilesFilesystemID)

	// parse internal tags into the appropriate configuration
	nodeSelector, ok := task.Tags["_NODE_SELECTOR"]
	if ok {
		// _NODE_SELECTOR expected format: "role:workflow"
		key, value, ok := strings.Cut(nodeSelector, ":")
		if !ok {
			return errorResponse(http.StatusInternalServerError, fmt.Sprintf("invalid _NODE_SELECTOR format: '%s'", nodeSelector))
		}
		configuration.Kubernetes.NodeSelector = map[string]string{key: value}
		logger.Info("Configuration", "NodeSelector", configuration.Kubernetes.NodeSelector)
	}
	tolerations, ok := task.Tags["_TOLERATIONS"]
	if ok {
		// _TOLERATIONS expected format: "Key:role,Operator:Equal,Value:workflow,Effect:NoSchedule"
		pairs := strings.Split(tolerations, ",")
		res := make(map[string]string)
		for _, pair := range pairs {
			key, value, ok := strings.Cut(pair, ":")
			if ok {
				res[key] = value
			}
		}
		expectedKeys := []string{"Key", "Operator", "Value", "Effect"}
		for _, k := range expectedKeys {
			if _, ok := res[k]; !ok {
				return errorResponse(http.StatusInternalServerError, fmt.Sprintf("missing _TOLERATIONS key '%s': '%s'", k, tolerations))
			}
		}
		configuration.Kubernetes.Tolerations = []*config.Toleration{
			{
				Key:      res["Key"],
				Operator: res["Operator"],
				Value:    res["Value"],
				Effect:   res["Effect"],
			},
		}
		logger.Info("Configuration", "Tolerations", configuration.Kubernetes.Tolerations)
	}

	return &proto.JobResponse{Code: http.StatusOK, Config: configuration, Task: task}, nil
}

func main() {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: proto.Handshake,
		Plugins: map[string]plugin.Plugin{
			"authorize": &proto.AuthorizePlugin{Impl: &Authorize{}},
		},

		// A non-nil value here enables gRPC serving for this plugin...
		GRPCServer: plugin.DefaultGRPCServer,
	})
}

// applyS3FilesFilesystemID fills the user's filesystem ID into the Kubernetes
// storage templates. Templates that need an ID the user doesn't have are dropped,
// so Funnel falls back to its legacy PVTemplate/PVCTemplate behavior.
func applyS3FilesFilesystemID(k8s *config.Kubernetes, filesystemID string) {
	userHasFilesystem := filesystemID != ""

	if k8s == nil || k8s.Storage == nil {
		if userHasFilesystem {
			logger.Warn("User has an S3 Files filesystem ID but Kubernetes.Storage is not configured; ignoring it", "S3FilesFilesystemId", filesystemID)
		}
		return
	}

	templates := storageTemplates(k8s.Storage)
	placeholders := countPlaceholders(templates)

	switch {
	case placeholders == 0:
		if userHasFilesystem {
			logger.Warn("Kubernetes.Storage has no S3 Files filesystem ID placeholder", "placeholder", s3FilesFilesystemIDPlaceholder)
		}
	case !userHasFilesystem:
		logger.Info("User has no S3 Files filesystem ID; using legacy Kubernetes storage")
		k8s.Storage = nil
	default:
		replacePlaceholders(templates, filesystemID)
		logger.Info("Configuration", "S3FilesFilesystemId", filesystemID, "replacements", placeholders)
	}
}

func storageTemplates(st *config.KubernetesStorage) []*structpb.Struct {
	var templates []*structpb.Struct
	templates = append(templates, st.Volumes...)
	templates = append(templates, st.VolumeMounts...)
	templates = append(templates, st.VolumeClaimTemplates...)
	templates = append(templates, st.PersistentVolumeTemplates...)
	return templates
}

func countPlaceholders(templates []*structpb.Struct) int {
	count := 0
	forEachTemplateString(templates, func(s *structpb.Value_StringValue) {
		count += strings.Count(s.StringValue, s3FilesFilesystemIDPlaceholder)
	})
	return count
}

func replacePlaceholders(templates []*structpb.Struct, filesystemID string) {
	forEachTemplateString(templates, func(s *structpb.Value_StringValue) {
		s.StringValue = strings.ReplaceAll(s.StringValue, s3FilesFilesystemIDPlaceholder, filesystemID)
	})
}

func forEachTemplateString(templates []*structpb.Struct, visit func(*structpb.Value_StringValue)) {
	for _, template := range templates {
		walkStrings(structpb.NewStructValue(template), visit)
	}
}

func walkStrings(v *structpb.Value, visit func(*structpb.Value_StringValue)) {
	switch kind := v.GetKind().(type) {
	case *structpb.Value_StringValue:
		visit(kind)
	case *structpb.Value_StructValue:
		for _, field := range kind.StructValue.GetFields() {
			walkStrings(field, visit)
		}
	case *structpb.Value_ListValue:
		for _, item := range kind.ListValue.GetValues() {
			walkStrings(item, visit)
		}
	}
}
