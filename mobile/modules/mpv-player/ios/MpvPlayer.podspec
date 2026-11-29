require_relative 'fetch_mpvkit'

Pod::Spec.new do |s|
  s.name           = 'MpvPlayer'
  s.version        = '1.0.0'
  s.summary        = "Movie Night's built-in video player, on libmpv"
  s.description    = 'A native view that plays a stream with libmpv (MPVKit) and draws it with Metal through MoltenVK.'
  s.license        = 'AGPL-3.0-or-later'
  s.author         = 'Movie Night'
  s.homepage       = 'https://github.com/mpvkit/MPVKit'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { git: '' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'

  s.source_files = '*.swift'
  # Mozilla's root certificates (curl.se/ca/cacert.pem): FFmpeg's GnuTLS has
  # no access to the iPhone's trust store.
  s.resource_bundles = { 'MpvPlayer' => ['cacert.pem'] }

  s.vendored_frameworks = MpvKitFetch.ensure(File.join(__dir__, 'vendor')).map { |p| "vendor/#{File.basename(p)}" }
  # What MPVKit's Package.swift links for its LGPL product.
  s.frameworks = %w[AVFoundation AudioToolbox CoreAudio CoreFoundation CoreMedia CoreVideo Metal QuartzCore VideoToolbox]
  s.libraries = %w[bz2 c++ expat iconv resolv xml2 z]

  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }
end
