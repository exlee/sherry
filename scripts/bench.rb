#!/usr/bin/env ruby
# Runs the Go benchmarks when the machine is idle enough for stable numbers.
# On high load the run is skipped and does not fail.
# Usage: scripts/bench.rb [MAX_LOAD_PER_CPU]   (default 0.5)
require "etc"

max = Float(ARGV.fetch(0, "0.5"))
raw = File.exist?("/proc/loadavg") ? File.read("/proc/loadavg") : `sysctl -n vm.loadavg`
load1 = raw.scan(/\d+\.\d+/).first.to_f
per_cpu = load1 / Etc.nprocessors

if per_cpu > max
  puts format("bench: skipped, load %.2f per CPU is above %.2f", per_cpu, max)
  exit 0
end

puts format("bench: load %.2f per CPU", per_cpu)
exec("go", "test", "./...", "-run", "^$", "-bench", ".", "-benchmem", "-count", "1")
