# Tasks for building and checking sherry. `rake -T` lists them.

TOOL = "go tool -modfile=tools/go.mod".freeze

desc "Typecheck and bundle the frontend into internal/server/dist"
task :web do
  Dir.chdir("web") { sh "pnpm install --frozen-lockfile && pnpm build" }
end

desc "Build the self-contained binary"
task :build do
  sh "go build -o sherry ."
end

desc "Unit and property tests (Go and TypeScript)"
task :test do
  sh "go test -race ./..."
  sh "pnpm -C web test"
end

desc "Tests that run real bash, PTYs and the WebSocket server"
task :integration do
  sh "go test -race -tags integration ./..."
end

desc "Run every fuzz target, DURATION each (default 10s)"
task :fuzz, [:duration] do |_, args|
  sh "ruby scripts/fuzz.rb #{args.fetch(:duration, '10s')}"
end

desc "Benchmarks, skipped on high load"
task :bench do
  sh "ruby scripts/bench.rb"
end

desc "Headless Chrome test of the editor; saves e2e/out/editor.png"
task e2e: :build do
  sh "node e2e/editor.mjs ./sherry"
end

desc "golangci-lint with every linter, nilaway, govulncheck"
task :lint do
  sh "#{TOOL} golangci-lint run ./..."
  sh "#{TOOL} nilaway -include-pkgs=axk.sh/sherry -test=false ./..."
  sh "#{TOOL} govulncheck ./..."
end

desc "Everything that gates a change"
task check: %i[lint test integration fuzz bench e2e]

task default: :check
