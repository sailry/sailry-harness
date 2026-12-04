import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../l10n/language.dart';
import '../ui/theme.dart';

class AppPreferences extends ChangeNotifier {
  AppPreferences({
    SharedPreferencesAsync? preferences,
    this.persist = true,
    this.onError,
  }) : _provided = preferences;

  static const _routeKey = 'navigation.route';
  final SharedPreferencesAsync? _provided;
  late final _preferences = _provided ?? SharedPreferencesAsync();
  final bool persist;
  final VoidCallback? onError;
  ThemeMode mode = ThemeMode.dark;
  Brand brand = Brand.orange;
  AppLanguage language = AppLanguage.chinese;
  final ValueNotifier<String?> routeNotifier = ValueNotifier<String?>(null);
  String? get route => routeNotifier.value;
  bool notifications = true;
  bool loaded = false;
  bool notificationsEdited = false;
  bool _themeEdited = false;
  bool _brandEdited = false;
  bool _languageEdited = false;
  bool _routeEdited = false;
  Future<void> _routeWrite = Future.value();
  bool _closed = false;

  Future<void> load() async {
    if (!persist || _closed) return;
    try {
      final saved = await _preferences.getString('theme');
      final brand = await _preferences.getString('brand');
      final language = await _preferences.getString('language');
      final notifications =
          await _preferences.getBool('notifications.in_app') ?? true;
      final route = await _preferences.getString(_routeKey);
      if (_closed) return;
      if (!_themeEdited) {
        mode =
            ThemeMode.values.where((mode) => mode.name == saved).firstOrNull ??
            ThemeMode.dark;
      }
      if (!_brandEdited) {
        this.brand =
            Brand.values.where((item) => item.name == brand).firstOrNull ??
            Brand.orange;
      }
      if (!notificationsEdited) this.notifications = notifications;
      if (!_routeEdited) routeNotifier.value = route;
      if (!_languageEdited) {
        this.language =
            AppLanguage.values
                .where((item) => item.name == language)
                .firstOrNull ??
            AppLanguage.chinese;
      }
      loaded = true;
      notifyListeners();
    } catch (_) {
      if (!_closed) onError?.call();
    }
  }

  Future<void> _save(Future<void> Function() save) async {
    if (!persist) return;
    try {
      await save();
    } catch (_) {
      if (!_closed) onError?.call();
    }
  }

  Future<void> setTheme(ThemeMode mode) async {
    if (_closed) return;
    _themeEdited = true;
    this.mode = mode;
    notifyListeners();
    await _save(() => _preferences.setString('theme', mode.name));
  }

  Future<void> setBrand(Brand brand) async {
    if (_closed) return;
    _brandEdited = true;
    this.brand = brand;
    notifyListeners();
    await _save(() => _preferences.setString('brand', brand.name));
  }

  Future<void> setLanguage(AppLanguage language) async {
    if (_closed) return;
    _languageEdited = true;
    this.language = language;
    notifyListeners();
    await _save(() => _preferences.setString('language', language.name));
  }

  Future<void> setNotifications(bool enabled) async {
    if (_closed) return;
    notificationsEdited = true;
    notifications = enabled;
    notifyListeners();
    await _save(() => _preferences.setBool('notifications.in_app', enabled));
  }

  Future<void> setRoute(String id) {
    if (_closed) return Future.value();
    _routeEdited = true;
    if (routeNotifier.value != id) {
      routeNotifier.value = id;
    }
    _routeWrite = _routeWrite.then(
      (_) => _save(() => _preferences.setString(_routeKey, id)),
    );
    return _routeWrite;
  }

  @override
  void dispose() {
    _closed = true;
    routeNotifier.dispose();
    super.dispose();
  }
}
