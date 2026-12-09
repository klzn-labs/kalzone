package router

type Dynamic struct {
	HTTP httpConfig `yaml:"http"`
}

type httpConfig struct {
	Routers  map[string]route      `yaml:"routers"`
	Services map[string]serviceDef `yaml:"services"`
}

type route struct {
	EntryPoints []string   `yaml:"entryPoints"`
	Rule        string     `yaml:"rule"`
	Service     string     `yaml:"service"`
	TLS         *tlsConfig `yaml:"tls,omitempty"`
}

type tlsConfig struct {
	CertResolver string `yaml:"certResolver"`
}

type serviceDef struct {
	Weighted     *weighted     `yaml:"weighted,omitempty"`
	LoadBalancer *loadBalancer `yaml:"loadBalancer,omitempty"`
}

type weighted struct {
	Services []weightedRef `yaml:"services"`
}

type weightedRef struct {
	Name   string `yaml:"name"`
	Weight int    `yaml:"weight"`
}

type loadBalancer struct {
	Servers []server `yaml:"servers"`
}

type server struct {
	URL string `yaml:"url"`
}
