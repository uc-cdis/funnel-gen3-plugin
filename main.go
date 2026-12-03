package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"

	"github.com/calypr/funnel/api/config"
	proto "github.com/calypr/funnel/api/plugin"
	"github.com/calypr/funnel/api/tes"
)

func run(params map[string]string, header map[string]*proto.StringList,
	config *config.Config, task *tes.Task,
	taskType proto.Type, dir string) (string, error) {

	client, err := startPluginClient(dir)
	if err != nil {
		return "", err
	}
	defer client.Kill()

	authorize, err := dispenseAuthorize(client)
	if err != nil {
		return "", err
	}

	resp, err := authorize.PluginAction(params, header, config, task, taskType)
	if err != nil {
		return "", fmt.Errorf("failed to authorize: %w", err)
	}

	return resp.String(), nil
}

func startPluginClient(dir string) (*goplugin.Client, error) {
	binaries, err := goplugin.Discover("*", filepath.Clean(dir))
	if err != nil {
		return nil, fmt.Errorf("failed to discover plugins: %w", err)
	}
	if len(binaries) == 0 {
		return nil, fmt.Errorf("no plugins found in %s", dir)
	}

	return goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig:  proto.Handshake,
		Plugins:          proto.PluginMap,
		Logger:           hclog.New(&hclog.LoggerOptions{Name: "plugin", Level: hclog.Trace}),
		Cmd:              exec.Command(binaries[0]),
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolNetRPC, goplugin.ProtocolGRPC},
	}), nil
}

func dispenseAuthorize(client *goplugin.Client) (proto.Authorize, error) {
	rpcClient, err := client.Client()
	if err != nil {
		return nil, fmt.Errorf("failed to get client: %w", err)
	}

	raw, err := rpcClient.Dispense("authorize")
	if err != nil {
		return nil, fmt.Errorf("failed to dispense plugin: %w", err)
	}

	authorize, ok := raw.(proto.Authorize)
	if !ok {
		return nil, fmt.Errorf("plugin %T does not implement Authorize", raw)
	}
	return authorize, nil
}

func main() {
	if len(os.Args) < 3 {
		fmt.Printf("Usage: %s <USER> <HOST>\n", os.Args[0])
		os.Exit(1)
	}
	user := os.Args[1]
	host := os.Args[2]
	dir := "build/plugins"
	params := map[string]string{
		"user": user,
		"host": host,
	}

	headers := map[string]*proto.StringList{}
	config := &config.Config{}
	var task *tes.Task
	var taskType proto.Type

	out, err := run(params, headers, config, task, taskType, dir)
	if err != nil {
		fmt.Println("Error calling plugin:", err)
		os.Exit(1)
	}

	fmt.Println("OUT: ", out)
	os.Exit(0)
}
