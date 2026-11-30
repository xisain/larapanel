package services

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisKeyspaceEntry describes keys/expires in a single Redis DB index (0-15).
type RedisKeyspaceEntry struct {
	DB      int   `json:"db"`
	Keys    int64 `json:"keys"`
	Expires int64 `json:"expires"`
}

// RedisStats holds live Redis 7 telemetry.
type RedisStats struct {
	Available        bool                 `json:"available"`
	Version          string               `json:"version"`
	ConnectedClients int64                `json:"connected_clients"`
	UsedMemoryBytes  int64                `json:"used_memory_bytes"`
	MaxMemoryBytes   int64                `json:"max_memory_bytes"`
	MemoryPolicy     string               `json:"memory_policy"`
	UptimeSeconds    int64                `json:"uptime_seconds"`
	Keyspace         []RedisKeyspaceEntry `json:"keyspace"`
	Error            string               `json:"error,omitempty"`
}

// RedisService inspects and manages the local shared Redis 7 instance.
type RedisService struct {
	addr     string
	password string
	devMode  bool
}

// NewRedisService constructs a RedisService.
func NewRedisService(addr, password string, devMode bool) *RedisService {
	return &RedisService{addr: addr, password: password, devMode: devMode}
}

func (s *RedisService) client(dbIndex int) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:        s.addr,
		Password:    s.password,
		DB:          dbIndex,
		DialTimeout: 3 * time.Second,
		ReadTimeout: 3 * time.Second,
	})
}

// Stats parses Redis INFO output for memory, clients, and keyspace.
func (s *RedisService) Stats(ctx context.Context) RedisStats {
	if s.devMode {
		return RedisStats{
			Available:    false,
			Version:      "7.x (dev-mode)",
			MemoryPolicy: "noeviction",
			Keyspace:     []RedisKeyspaceEntry{},
			Error:        "dev-mode: live Redis inspection disabled",
		}
	}
	rdb := s.client(0)
	defer rdb.Close()

	infoStr, err := rdb.Info(ctx, "server", "clients", "memory", "keyspace").Result()
	if err != nil {
		return RedisStats{Available: false, Keyspace: []RedisKeyspaceEntry{}, Error: err.Error()}
	}
	return ParseRedisInfo(infoStr)
}

// FlushDB clears all keys in a single Redis DB index (0-15).
func (s *RedisService) FlushDB(ctx context.Context, dbIndex int) error {
	if dbIndex < 0 || dbIndex > 15 {
		return fmt.Errorf("redis db index must be between 0 and 15")
	}
	if s.devMode {
		return nil
	}
	rdb := s.client(dbIndex)
	defer rdb.Close()
	return rdb.FlushDB(ctx).Err()
}

// EnvVars returns Laravel .env key/value pairs for Redis.
func (s *RedisService) EnvVars(dbIndex int) map[string]string {
	return map[string]string{
		"REDIS_CLIENT":     "phpredis",
		"REDIS_HOST":       "127.0.0.1",
		"REDIS_PORT":       "6379",
		"REDIS_PASSWORD":   s.password,
		"REDIS_DB":         strconv.Itoa(dbIndex),
		"REDIS_CACHE_DB":   strconv.Itoa(dbIndex),
		"CACHE_STORE":      "redis",
		"SESSION_DRIVER":   "redis",
		"QUEUE_CONNECTION": "redis",
	}
}

// ParseRedisInfo parses Redis INFO text into RedisStats.
func ParseRedisInfo(info string) RedisStats {
	stats := RedisStats{
		Available: true,
		Keyspace:  make([]RedisKeyspaceEntry, 0),
	}
	for _, rawLine := range strings.Split(info, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		k := line[:colon]
		v := line[colon+1:]

		switch k {
		case "redis_version":
			stats.Version = v
		case "connected_clients":
			stats.ConnectedClients, _ = strconv.ParseInt(v, 10, 64)
		case "used_memory":
			stats.UsedMemoryBytes, _ = strconv.ParseInt(v, 10, 64)
		case "maxmemory":
			stats.MaxMemoryBytes, _ = strconv.ParseInt(v, 10, 64)
		case "maxmemory_policy":
			stats.MemoryPolicy = v
		case "uptime_in_seconds":
			stats.UptimeSeconds, _ = strconv.ParseInt(v, 10, 64)
		default:
			if strings.HasPrefix(k, "db") {
				idx, err := strconv.Atoi(strings.TrimPrefix(k, "db"))
				if err == nil {
					entry := RedisKeyspaceEntry{DB: idx}
					for _, part := range strings.Split(v, ",") {
						kv := strings.SplitN(part, "=", 2)
						if len(kv) != 2 {
							continue
						}
						switch kv[0] {
						case "keys":
							entry.Keys, _ = strconv.ParseInt(kv[1], 10, 64)
						case "expires":
							entry.Expires, _ = strconv.ParseInt(kv[1], 10, 64)
						}
					}
					stats.Keyspace = append(stats.Keyspace, entry)
				}
			}
		}
	}
	sort.Slice(stats.Keyspace, func(i, j int) bool {
		return stats.Keyspace[i].DB < stats.Keyspace[j].DB
	})
	return stats
}
