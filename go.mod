module github.com/choism4/gouri

go 1.25.0

require (
	github.com/andybalholm/brotli v1.3.0 // gouri:optional=httpbrotli,assetbrotli
	github.com/ebitengine/purego v0.11.3
	github.com/go-mysql-org/go-mysql v1.17.1 // gouri:optional=sqlmysql
	github.com/jackc/pgx/v5 v5.13.0 // gouri:optional=sqlpostgres
	github.com/klauspost/compress v1.20.3 // gouri:optional=httpzstd,sqlmysql
	golang.org/x/net v0.58.0
	golang.org/x/text v0.41.0 // gouri:optional=shellencoding,sqlmysql,sqlpostgres
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect; gouri:optional=sqlmysql
	github.com/coreos/go-semver v0.3.1 // indirect; gouri:optional=sqlmysql
	github.com/google/uuid v1.6.0 // indirect; gouri:optional=sqlmysql
	github.com/jackc/pgpassfile v1.0.0 // indirect; gouri:optional=sqlpostgres
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect; gouri:optional=sqlpostgres
	github.com/jackc/puddle/v2 v2.2.3 // indirect; gouri:optional=sqlpostgres
	github.com/pingcap/errors v0.11.5-0.20260310054046-9c8b3586e4b2 // indirect; gouri:optional=sqlmysql
	github.com/pingcap/log v1.1.1-0.20260227082333-572e590d08f1 // indirect; gouri:optional=sqlmysql
	github.com/pingcap/tidb/pkg/parser v0.0.0-20260504140133-511dba1dbe17 // indirect; gouri:optional=sqlmysql
	go.uber.org/atomic v1.11.0 // indirect; gouri:optional=sqlmysql
	go.uber.org/multierr v1.11.0 // indirect; gouri:optional=sqlmysql
	go.uber.org/zap v1.28.0 // indirect; gouri:optional=sqlmysql
	golang.org/x/sync v0.22.0 // indirect; gouri:optional=sqlpostgres
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect; gouri:optional=sqlmysql
)
