package SSH

import (
	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/gliderlabs/ssh"
	log "github.com/sirupsen/logrus"
)

// initServer builds the service's SSH server and hands it to serve on its own
// goroutine, so a test can run the handlers on its own listener.
func (sshStrategy *SSHStrategy) initServer(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, serve func(*ssh.Server) error) error {
	server := sshStrategy.newServer(servConf, tr)
	go func() {
		if err := serve(server); err != nil {
			log.Errorf("error during init SSH Protocol: %s", err.Error())
		}
	}()
	return nil
}
