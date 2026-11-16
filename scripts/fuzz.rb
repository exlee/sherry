#!/usr/bin/env ruby
# Runs every Go fuzz target for a fixed time, one target per `go test` call.
# Usage: scripts/fuzz.rb [DURATION]   (default 10s per target)
require "open3"

duration = ARGV.fetch(0, "10s")
targets = Dir["internal/**/*_test.go"].flat_map do |file|
  File.read(file).scan(/^func (Fuzz\w+)\(/).flatten.map { |name| [File.dirname(file), name] }
end

failed = []
targets.each_with_index do |(dir, name), index|
  puts "[#{index + 1}/#{targets.size}] #{dir} #{name} (#{duration})"
  out, status = Open3.capture2e("go", "test", "./#{dir}", "-run", "^$", "-fuzz", "^#{name}$", "-fuzztime", duration)
  next if status.success?

  puts out
  failed << "#{dir} #{name}"
end

abort "fuzz failures:\n  #{failed.join("\n  ")}" unless failed.empty?
puts "fuzz: #{targets.size} targets passed"
