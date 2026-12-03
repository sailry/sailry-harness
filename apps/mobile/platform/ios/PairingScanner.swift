import AVFoundation
import Flutter
import PhotosUI
import UIKit
import CoreImage

/// Reads a QR payload for Flutter. Link authenticates and consumes the invitation.
final class PairingScanner: NSObject, FlutterPlugin {
  private var active = false

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "sailry/pairing_scanner", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(PairingScanner(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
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
