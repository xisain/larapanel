package caddy

import (
	"fmt"
	"strings"

	"larapanel/internal/model"
)

// BuildConfig builds the declarative Caddy v2 JSON configuration for loopback Cloudflare Tunnel ingress.
func BuildConfig(sites []model.Site, sitesBaseDir string) map[string]any {
	routes := make([]map[string]any, 0, len(sites))

	for _, site := range sites {
		hosts := make([]string, 0, 1+len(site.Aliases))
		hosts = append(hosts, strings.ToLower(strings.TrimSpace(site.Domain)))
		for _, alias := range site.Aliases {
			a := strings.ToLower(strings.TrimSpace(alias))
			if a != "" {
				hosts = append(hosts, a)
			}
		}

		fastcgiTransport := map[string]any{
			"protocol":      "fastcgi",
			"split_path":    []string{".php"},
			"read_timeout":  "60s",
			"write_timeout": "60s",
		}
		if site.ForceHTTPS {
			fastcgiTransport["env"] = map[string]string{
				"HTTPS": "on",
			}
		}

		docRoot := fmt.Sprintf("%s/%s/current/public", strings.TrimRight(sitesBaseDir, "/"), site.Slug)
		sockDial := "unix/" + model.FPMSocketPath(site.PHPVersion, site.Slug)

		siteRoute := map[string]any{
			"match": []map[string]any{
				{"host": hosts},
			},
			"handle": []map[string]any{
				{
					"handler": "subroute",
					"routes": []map[string]any{
						{
							"match": []map[string]any{
								{"path": []string{"/.env*", "/.git*", "/.htaccess"}},
							},
							"handle": []map[string]any{
								{"handler": "static_response", "status_code": 404},
							},
							"terminal": true,
						},
						{
							"handle": []map[string]any{
								{
									"handler": "vars",
									"root":    docRoot,
								},
								{
									"handler": "headers",
									"response": map[string]any{
										"set": map[string][]string{
											"X-Frame-Options":        {"SAMEORIGIN"},
											"X-Content-Type-Options": {"nosniff"},
											"Referrer-Policy":        {"strict-origin-when-cross-origin"},
										},
										"delete": []string{"X-Powered-By", "Server"},
									},
								},
								{
									"handler": "encode",
									"encodings": map[string]any{
										"zstd": map[string]any{},
										"gzip": map[string]any{},
									},
									"prefer": []string{"zstd", "gzip"},
								},
							},
						},
						{
							"match": []map[string]any{
								{
									"file": map[string]any{
										"try_files":  []string{"{http.request.uri.path}/index.php", "{http.request.uri.path}", "index.php"},
										"try_policy": "first_exist_fallback",
										"split_path": []string{".php"},
									},
								},
							},
							"handle": []map[string]any{
								{
									"handler": "rewrite",
									"uri":     "{http.matchers.file.relative}",
								},
							},
						},
						{
							"match": []map[string]any{
								{"path": []string{"*.php"}},
							},
							"handle": []map[string]any{
								{
									"handler":   "reverse_proxy",
									"transport": fastcgiTransport,
									"upstreams": []map[string]any{
										{"dial": sockDial},
									},
								},
							},
						},
						{
							"handle": []map[string]any{
								{"handler": "file_server"},
							},
						},
					},
				},
			},
			"terminal": true,
		}
		routes = append(routes, siteRoute)
	}

	return map[string]any{
		"admin": map[string]any{
			"listen": "127.0.0.1:2019",
		},
		"logging": map[string]any{
			"logs": map[string]any{
				"default": map[string]any{
					"level": "WARN",
				},
			},
		},
		"apps": map[string]any{
			"http": map[string]any{
				"servers": map[string]any{
					"srv_tunnel": map[string]any{
						"listen": []string{"127.0.0.1:80"},
						"automatic_https": map[string]any{
							"disable": true,
						},
						"trusted_proxies": map[string]any{
							"source": "static",
							"ranges": []string{"127.0.0.1/32", "::1/128"},
						},
						"routes": routes,
					},
				},
			},
		},
	}
}
