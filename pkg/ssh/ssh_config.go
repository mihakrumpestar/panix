package ssh

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/kevinburke/ssh_config"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

type SSHConfig struct {
	sshConfig *ssh_config.Config
}

var sshConfigCache = struct {
	sync.Mutex

	configs map[string]*SSHConfig
}{configs: make(map[string]*SSHConfig)}

// getCachedSSHConfig does a best-effort, read-only lookup for Panix's
// endpoint metadata. Do not execute ssh -G here: even config eval uses this
// path, and OpenSSH can run local Match exec hooks while reading its config.
func getCachedSSHConfig(configFile string) *SSHConfig {
	if configFile == "none" {
		return nil
	}

	cfgPath := configFile
	if cfgPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Warn().Err(err).Msg("SSH config not available, alias resolution will be skipped")

			return nil
		}

		cfgPath = filepath.Join(home, ".ssh", "config")
	}

	sshConfigCache.Lock()
	defer sshConfigCache.Unlock()

	cfg, exists := sshConfigCache.configs[cfgPath]
	if !exists {
		cfg = readSSHConfig(cfgPath)
		sshConfigCache.configs[cfgPath] = cfg
	}

	return cfg
}

func readSSHConfig(cfgPath string) *SSHConfig {
	sshCfgRaw, err := os.Open(cfgPath) // #nosec G304 -- the caller selects the same read-only file for OpenSSH
	if err != nil {
		// The path may come from NIX_SSHOPTS.
		log.Warn().Msg("SSH config not available, alias resolution will be skipped")

		return nil
	}

	defer func() {
		closeErr := sshCfgRaw.Close()
		if closeErr != nil {
			log.Error().Err(closeErr).Msg("failed to close SSH config file")
		}
	}()

	sshCfg, err := ssh_config.Decode(sshCfgRaw)
	if err != nil {
		// The parser may include config values in its error text.
		log.Warn().Msg("failed to parse SSH config, alias resolution will be skipped")

		return nil
	}

	return &SSHConfig{sshCfg}
}

func (sc *SSHConfig) RetrieveFullParamsFromSSHConfig(sshClient *SSHClient) error {
	if sc == nil {
		return nil
	}

	alias := sshClient.Hostname

	hostname, err := sc.sshConfig.Get(alias, "HostName")
	if err != nil {
		return errors.Wrapf(err, "failed to get HostName for alias %q", alias)
	}

	if hostname != "" {
		// HostName expands only %h and %%. Replace both in one pass so
		// %%h stays literal rather than being expanded a second time.
		sshClient.Hostname = strings.NewReplacer("%%", "%", "%h", alias).Replace(hostname)
	}

	portRaw, err := sc.sshConfig.Get(alias, "Port")
	if err != nil {
		log.Warn().Err(err).Str("alias", alias).Msg("failed to read Port from SSH config")
	}

	if portRaw != "" {
		var port64 uint64

		port64, err = strconv.ParseUint(portRaw, 10, 16)
		if err != nil {
			return errors.Wrapf(err, "failed to parse Port for alias %q", alias)
		}

		sshClient.Port = uint16(port64)
	}

	username, err := sc.sshConfig.Get(alias, "User")
	if err != nil {
		log.Warn().Err(err).Str("alias", alias).Msg("failed to read User from SSH config")
	}

	if username != "" {
		sshClient.Username = username
	}

	return nil
}
