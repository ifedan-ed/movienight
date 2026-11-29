# Fetches MPVKit's prebuilt libmpv and FFmpeg (static xcframeworks) for the
# MpvPlayer pod, at `pod install` time, so nothing binary is committed.
#
# Why not Swift Package Manager: MPVKit ships only as a Swift package, and
# React Native's spm_dependency links a package into the pod's static library
# but not into the app, which then fails to link (its own warning says so for
# static builds, which Expo apps are). The xcframeworks the package points to
# are plain release downloads, so they are fetched here from the same URLs,
# checked against the same SHA-256 sums (mpvkit.json, copied from MPVKit's
# Package.swift), and handed to CocoaPods as vendored frameworks, which it
# links into the app properly.
require 'digest'
require 'fileutils'
require 'json'
require 'tmpdir'

module MpvKitFetch
  MANIFEST = File.join(__dir__, 'mpvkit.json')

  # Returns the vendored xcframework paths, fetching what is missing. A
  # version stamp makes a manifest change fetch everything again.
  def self.ensure(dest)
    manifest = JSON.parse(File.read(MANIFEST))
    stamp = File.join(dest, '.version')
    names = manifest['frameworks'].map { |f| f['name'] }
    complete = File.exist?(stamp) && File.read(stamp).strip == manifest['version'] &&
               names.all? { |n| File.directory?(File.join(dest, "#{n}.xcframework")) }
    unless complete
      FileUtils.rm_rf(dest)
      FileUtils.mkdir_p(dest)
      manifest['frameworks'].each { |f| fetch(f, dest) }
      File.write(stamp, manifest['version'])
    end
    names.map { |n| File.join(dest, "#{n}.xcframework") }
  end

  def self.fetch(framework, dest)
    Dir.mktmpdir('mpvkit') do |tmp|
      zip = File.join(tmp, "#{framework['name']}.zip")
      Pod::UI.puts "[MpvPlayer] Fetching #{framework['name']}" if defined?(Pod::UI)
      ok = system('curl', '-fsSL', '--retry', '3', '-o', zip, framework['url'])
      raise "[MpvPlayer] Download failed: #{framework['url']}" unless ok
      sum = Digest::SHA256.file(zip).hexdigest
      raise "[MpvPlayer] Checksum mismatch for #{framework['name']}: #{sum}" unless sum == framework['sha256']
      out = File.join(tmp, 'out')
      raise "[MpvPlayer] Unzip failed: #{framework['name']}" unless system('unzip', '-q', zip, '-d', out)
      found = Dir.glob(File.join(out, '**', "#{framework['name']}.xcframework")).first
      raise "[MpvPlayer] #{framework['name']}.xcframework not in its zip" unless found
      FileUtils.mv(found, dest)
    end
  end
end
