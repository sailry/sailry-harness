import AVFoundation
import CoreImage
import CoreTelephony
import Flutter
import PhotosUI
import UIKit

/// Reads a QR payload for Flutter and triggers iOS native network permission
/// prompts (URLSession) that raw Go sockets do not reliably invoke on China
/// Mainland devices. Link authenticates and consumes the invitation.
final class PairingScanner: NSObject, FlutterPlugin {
  private static var configuredPairingOrigin: String {
    (Bundle.main.object(forInfoDictionaryKey: "SailryPairingOrigin") as? String)?
      .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
  }
  private var active = false

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "sailry/pairing_scanner", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(PairingScanner(), channel: channel)
  }

  private static var isChinaMainlandRegion: Bool {
    if #available(iOS 16.0, *) {
      return Locale.current.region?.identifier.uppercased() == "CN"
    }
    return Locale.current.regionCode?.uppercased() == "CN"
  }

  /// Launches a lightweight URLSession preflight on China Mainland devices so
  /// iOS presents the Wireless Data permission dialog without phoning home for
  /// non-CN or self-hosted users.
  static func preflightNetworkPermissionOnLaunch() {
    guard isChinaMainlandRegion else { return }
    preflightNetworkPermission()
  }

  /// Issues a lightweight native URLSession HEAD request so iOS presents the
  /// Wireless Data permission dialog on first launch or before pairing.
  static func preflightNetworkPermission(origin: String? = nil, completion: ((String) -> Void)? = nil) {
    let trimmed = origin?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    let cellular = CTCellularData()
    if trimmed.isEmpty && !isChinaMainlandRegion {
      completion?(cellular.restrictedState == .restricted ? "restricted" : "ok")
      return
    }
    let target = trimmed.isEmpty ? configuredPairingOrigin : trimmed
    guard !target.isEmpty,
          let url = URL(string: target),
          let scheme = url.scheme?.lowercased(),
          (scheme == "https" || scheme == "http"),
          let host = url.host, !host.isEmpty else {
      completion?(cellular.restrictedState == .restricted ? "restricted" : "ok")
      return
    }
    var request = URLRequest(url: url)
    request.httpMethod = "HEAD"
    request.timeoutInterval = 2.5
    request.cachePolicy = .reloadIgnoringLocalAndRemoteCacheData
    URLSession.shared.dataTask(with: request) { _, _, _ in
      let status = cellular.restrictedState == .restricted ? "restricted" : "ok"
      if let completion {
        DispatchQueue.main.async { completion(status) }
      }
    }.resume()
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    if call.method == "preflightNetwork" {
      PairingScanner.preflightNetworkPermission(origin: call.arguments as? String) { status in
        result(status)
      }
      return
    }
    guard call.method == "scan" else { result(FlutterMethodNotImplemented); return }
    guard !active else {
      result(FlutterError(code: "busy", message: nil, details: nil))
      return
    }
    let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
      .first { $0.activationState == .foregroundActive }
    guard var presenter = scene?.windows.first(where: { $0.isKeyWindow })?.rootViewController else {
      result(FlutterError(code: "camera_unavailable", message: nil, details: nil))
      return
    }
    while let next = presenter.presentedViewController { presenter = next }
    active = true
    let scanner = ScannerViewController()
    scanner.title = call.arguments as? String
    scanner.completion = { [weak self] value in
      self?.active = false
      result(value)
    }
    let navigation = UINavigationController(rootViewController: scanner)
    navigation.modalPresentationStyle = .fullScreen
    presenter.present(navigation, animated: true)
  }
}

private final class ScannerViewController: UIViewController, AVCaptureMetadataOutputObjectsDelegate, PHPickerViewControllerDelegate {
  var completion: FlutterResult?
  private let capture = AVCaptureSession()
  private let queue = DispatchQueue(label: "sailry.pairing.camera")
  private var preview: AVCaptureVideoPreviewLayer?

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = .systemBackground
    navigationItem.leftBarButtonItem = UIBarButtonItem(barButtonSystemItem: .cancel, target: self, action: #selector(cancel))
    navigationItem.rightBarButtonItem = UIBarButtonItem(image: UIImage(systemName: "photo"), style: .plain, target: self, action: #selector(pickImage))
  }

  override func viewDidAppear(_ animated: Bool) {
    super.viewDidAppear(animated)
    guard preview == nil, completion != nil, presentedViewController == nil else { return }
    guard let device = AVCaptureDevice.default(for: .video) else { pickImage(); return }
    AVCaptureDevice.requestAccess(for: .video) { granted in
      DispatchQueue.main.async { [weak self] in
        guard let self, self.completion != nil else { return }
        guard granted else { self.finish(FlutterError(code: "camera_unavailable", message: nil, details: nil)); return }
        self.start(device)
      }
    }
  }

  private func start(_ device: AVCaptureDevice) {
    let output = AVCaptureMetadataOutput()
    guard let input = try? AVCaptureDeviceInput(device: device), capture.canAddInput(input) else {
      finish(FlutterError(code: "camera_unavailable", message: nil, details: nil)); return
    }
    capture.addInput(input)
    guard capture.canAddOutput(output) else {
      finish(FlutterError(code: "camera_unavailable", message: nil, details: nil)); return
    }
    capture.addOutput(output)
    output.setMetadataObjectsDelegate(self, queue: .main)
    output.metadataObjectTypes = [.qr]
    let layer = AVCaptureVideoPreviewLayer(session: capture)
    layer.videoGravity = .resizeAspectFill
    layer.frame = view.bounds
    view.layer.insertSublayer(layer, at: 0)
    preview = layer
    queue.async { [capture] in capture.startRunning() }
  }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    preview?.frame = view.bounds
  }

  func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
    if presentedViewController == nil,
       let payload = (objects.first as? AVMetadataMachineReadableCodeObject)?.stringValue { finish(payload) }
  }

  @objc private func cancel() { finish(nil) }
  @objc private func pickImage() {
    guard presentedViewController == nil else { return }
    var config = PHPickerConfiguration()
    config.filter = .images
    let picker = PHPickerViewController(configuration: config)
    picker.delegate = self
    present(picker, animated: true)
  }

  func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
    guard let source = results.first?.itemProvider else { finish(nil); return }
    source.loadDataRepresentation(forTypeIdentifier: "public.image") { [weak self] data, _ in
      let detector = CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: [CIDetectorAccuracy: CIDetectorAccuracyHigh])
      let payload = data.flatMap { CIImage(data: $0) }.flatMap { image in
        (detector?.features(in: image).first as? CIQRCodeFeature)?.messageString
      }
      DispatchQueue.main.async {
        self?.finish(payload as Any? ?? FlutterError(code: "invalid_qr", message: nil, details: nil))
      }
    }
  }

  override func viewDidDisappear(_ animated: Bool) {
    super.viewDidDisappear(animated)
    if isBeingDismissed || navigationController?.isBeingDismissed == true {
      finish(nil)
    }
  }

  deinit {
    if Thread.isMainThread {
      finish(nil)
    } else {
      let result = completion
      completion = nil
      if let result {
        DispatchQueue.main.async { result(nil) }
      }
    }
  }

  private func finish(_ value: Any?) {
    guard let result = completion else { return }
    completion = nil
    queue.async { [capture] in if capture.isRunning { capture.stopRunning() } }
    if let presenter = navigationController?.presentingViewController {
      presenter.dismiss(animated: true) { result(value) }
    } else {
      result(value)
    }
  }
}
