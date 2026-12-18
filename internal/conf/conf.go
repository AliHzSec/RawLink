package conf

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/AliHzSec/rawlink/internal/flog"

	"github.com/goccy/go-yaml"
)

type Conf struct {
	Role      string    `yaml:"role"`
	Reverse   bool      `yaml:"reverse"`
	Log       Log       `yaml:"log"`
	Listen    Server    `yaml:"listen"`
	SOCKS5    []SOCKS5  `yaml:"socks5"`
	Forward   []Forward `yaml:"forward"`
	Network   Network   `yaml:"network"`
	Server    Server    `yaml:"server"`
	Client    Server    `yaml:"client"`
	Transport Transport `yaml:"transport"`
}

func LoadFromFile(path string) (*Conf, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var conf Conf

	if err := yaml.Unmarshal(data, &conf); err != nil {
		return nil, err
	}

	validRoles := []string{"client", "server"}
	if !slices.Contains(validRoles, conf.Role) {
		return nil, fmt.Errorf("role must be 'client' or 'server'")
	}

	conf.setDefaults()
	if err := conf.validate(); err != nil {
		return nil, err
	}

	return &conf, nil
}

func (c *Conf) setDefaults() {
	c.Log.setDefaults()
	c.Listen.setDefaults()
	for i := range c.SOCKS5 {
		c.SOCKS5[i].setDefaults()
	}
	for i := range c.Forward {
		c.Forward[i].setDefaults()
	}
	c.Network.setDefaults(c.Role)
	c.Server.setDefaults()
	c.Client.setDefaults()
	c.Transport.setDefaults(c.Role)
}

func (c *Conf) validate() error {
	var allErrors []error

	allErrors = append(allErrors, c.Log.validate()...)
	if c.Role == "client" && len(c.SOCKS5) == 0 && len(c.Forward) == 0 {
		flog.Warnf("client mode enabled but no SOCKS5 or forward configurations found")
	}
	for i := range c.SOCKS5 {
		errs := c.SOCKS5[i].validate()
		for _, err := range errs {
			allErrors = append(allErrors, fmt.Errorf("socks5[%d] %v", i, err))
		}
	}

	for i := range c.Forward {
		errs := c.Forward[i].validate()
		for _, err := range errs {
			allErrors = append(allErrors, fmt.Errorf("forward[%d] %v", i, err))
		}
	}

	allErrors = append(allErrors, c.Network.validate()...)
	allErrors = append(allErrors, c.Transport.validate()...)
	switch {
	case c.Role == "server" && !c.Reverse:
		allErrors = append(allErrors, c.Listen.validate()...)
	case c.Role == "server" && c.Reverse:
		allErrors = append(allErrors, c.validateDialer("client", &c.Client)...)
	case c.Role == "client" && !c.Reverse:
		allErrors = append(allErrors, c.validateDialer("server", &c.Server)...)
	case c.Role == "client" && c.Reverse:
		allErrors = append(allErrors, c.validateReverseClient()...)
	}
	return writeErr(allErrors)
}

// validateDialer checks the side that initiates the transport towards peer.
func (c *Conf) validateDialer(name string, peer *Server) []error {
	var errors []error
	for _, err := range peer.validate() {
		errors = append(errors, fmt.Errorf("%s %v", name, err))
	}
	if peer.Addr != nil {
		family, local := "IPv6", c.Network.IPv6.Addr
		if peer.Addr.IP.To4() != nil {
			family, local = "IPv4", c.Network.IPv4.Addr
		}
		if local == nil {
			errors = append(errors, fmt.Errorf("%s address is %s, but the %s interface is not configured", name, family, family))
		}
	}
	if c.Transport.Conn > 1 && c.Network.Port != 0 {
		errors = append(errors, fmt.Errorf("only one connection is allowed when a local port is explicitly set"))
	}
	return errors
}

func (c *Conf) validateReverseClient() []error {
	errors := c.Listen.validate()
	if c.Listen.Addr == nil {
		return errors
	}
	if c.Network.Port != c.Listen.Addr.Port {
		errors = append(errors, fmt.Errorf("reverse client: network address port (%d) must match listen port (%d)", c.Network.Port, c.Listen.Addr.Port))
	}
	// The packet capture claims every TCP packet to this port and the required
	// RST-drop rules would break a regular TCP listener sharing it.
	for i, f := range c.Forward {
		if f.Listen != nil && f.Listen.Port == c.Listen.Addr.Port {
			errors = append(errors, fmt.Errorf("forward[%d] listen port %d conflicts with the tunnel listen port", i, f.Listen.Port))
		}
	}
	for i, s := range c.SOCKS5 {
		if s.Listen != nil && s.Listen.Port == c.Listen.Addr.Port {
			errors = append(errors, fmt.Errorf("socks5[%d] listen port %d conflicts with the tunnel listen port", i, s.Listen.Port))
		}
	}
	return errors
}

func writeErr(allErrors []error) error {
	if len(allErrors) > 0 {
		var messages []string
		for _, err := range allErrors {
			messages = append(messages, err.Error())
		}
		return fmt.Errorf("validation failed:\n  - %s", strings.Join(messages, "\n  - "))
	}
	return nil
}
