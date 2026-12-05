import 'dart:ui';
import 'package:flutter/material.dart';

enum SurfaceKind { card, navigation, sheet }

enum StatusTone { neutral, success, danger, warning, running }

enum AccentTone { blue, green, yellow, purple }

/// The brand colors one may choose (Settings): selections and other brand
/// marks take the chosen one. Orange is Sailry's own.
enum Brand {
  orange(0xffbb5b34, 0xffdf9c70),
  blue(0xff2563eb, 0xff60a5fa),
  green(0xff3f7a46, 0xff8fc47a),
  purple(0xff7c3aed, 0xffb79cf5),
  pink(0xffc0407a, 0xfff08cb6),
  teal(0xff0f766e, 0xff5eead4);

  const Brand(this.light, this.dark);
  final int light;
  final int dark;

  Color color(Brightness brightness) =>
      Color(brightness == Brightness.dark ? dark : light);

  /// The localization key of the color's name.
  String get labelKey => 'brand${name[0].toUpperCase()}${name.substring(1)}';
}

/// The theme's brand color and the tint a selected row stands on.
/// The app's five text sizes. Pages use these instead of literal sizes;
/// figures meant to be read at a glance, such as usage totals, chart axes
/// and file-type badges, keep their own.
abstract final class TypeScale {
  /// Page headings.
  static const double title = 22;

  /// Card and conversation headings.
  static const double heading = 17;

  /// List titles, fields, buttons and message text.
  static const double body = 16;

  /// Second lines, previews and labels.
  static const double secondary = 14;

  /// Times, counts and badges.
  static const double caption = 12;
}

class SailryBrand extends ThemeExtension<SailryBrand> {
  const SailryBrand({required this.color, required this.selection});

  final Color color;
  final Color selection;

  @override
  SailryBrand copyWith({Color? color, Color? selection}) => SailryBrand(
    color: color ?? this.color,
    selection: selection ?? this.selection,
  );

  @override
  SailryBrand lerp(SailryBrand? other, double t) => other == null
      ? this
      : SailryBrand(
          color: Color.lerp(color, other.color, t)!,
          selection: Color.lerp(selection, other.selection, t)!,
        );
}

abstract final class SailryTheme {
  static final sheetBackdrop = ImageFilter.blur(sigmaX: 5, sigmaY: 5);
  static const Color darkInk = Color(0xff1c1b17);
  static const Color modalBarrier = Color(0x52000000);

  static Color accentColor(BuildContext context, AccentTone tone) =>
      _accent(Theme.of(context).brightness, tone);

  static Color link(Brightness brightness) =>
      _accent(brightness, AccentTone.blue);

  static Color _accent(Brightness brightness, AccentTone tone) {
    final (light, night) = switch (tone) {
      AccentTone.blue => (0xff2563eb, 0xff60a5fa),
      AccentTone.green => (0xff15803d, 0xff4ade80),
      AccentTone.yellow => (0xffa16207, 0xfffacc15),
      AccentTone.purple => (0xff9333ea, 0xffc084fc),
    };
    return Color(brightness == Brightness.dark ? night : light);
  }

  /// The brand of the theme in [context].
  /// A theme built without Sailry's extensions takes the default brand.
  static SailryBrand brand(BuildContext context) {
    final theme = Theme.of(context);
    final found = theme.extension<SailryBrand>();
    if (found != null) return found;
    final color = Brand.orange.color(theme.brightness);
    return SailryBrand(
      color: color,
      selection: color.withValues(
        alpha: theme.brightness == Brightness.dark ? .22 : .14,
      ),
    );
  }

  /// A menu item's style when it is the current choice: the brand's tint
  /// and color, as a selected list row has.
  static ButtonStyle selectedMenuItem(BuildContext context) {
    final brand = SailryTheme.brand(context);
    return MenuItemButton.styleFrom(
      backgroundColor: brand.selection,
      foregroundColor: brand.color,
      iconColor: brand.color,
    );
  }

  static Color statusColor(BuildContext context, StatusTone tone) {
    final colors = Theme.of(context).colorScheme;
    return switch (tone) {
      StatusTone.success => colors.tertiary,
      StatusTone.danger => colors.error,
      StatusTone.warning => colors.secondary,
      StatusTone.neutral => colors.onSurfaceVariant,
      StatusTone.running => accentColor(context, AccentTone.blue),
    };
  }

  static ThemeData of(Brightness brightness, [Brand choice = Brand.orange]) {
    final dark = brightness == Brightness.dark;
    final brand = choice.color(brightness);
    final selection = brand.withValues(alpha: dark ? .22 : .14);
    // Primary text sits near the extremes and secondary text clearly below
    // it, so titles and their second lines read as two levels.
    final ink = Color(dark ? 0xfff4f2ec : 0xff1f1e1a);
    final background = Color(dark ? 0xff101112 : 0xffeeebe6);
    final colors =
        ColorScheme.fromSeed(
          seedColor: const Color(0xff8c9873),
          brightness: brightness,
        ).copyWith(
          primary: Color(dark ? 0xffebe8dc : 0xff292925),
          onPrimary: Color(dark ? 0xff24251f : 0xfff5f2ec),
          primaryContainer: Color(dark ? 0x19b9bfa5 : 0x8cd5d2c9),
          onPrimaryContainer: ink,
          secondary: Color(dark ? 0xffdf9c70 : 0xffbb5b34),
          secondaryContainer: Color(dark ? 0x19b9bfa5 : 0x8cd5d2c9),
          onSecondaryContainer: ink,
          tertiary: Color(dark ? 0xffa4c886 : 0xff4a794e),
          surface: background,
          surfaceContainerLow: Color(dark ? 0x0cd4d9cc : 0x59dfddd7),
          surfaceContainer: Color(dark ? 0x0bc6cbbd : 0x5cffffff),
          surfaceContainerHigh: Color(dark ? 0x19b9bfa5 : 0x8cd5d2c9),
          surfaceContainerHighest: Color(dark ? 0x19b9bfa5 : 0x8cd5d2c9),
          surfaceTint: Colors.transparent,
          onSurface: ink,
          onSurfaceVariant: Color(dark ? 0xff85877e : 0xff85827a),
          outline: Color(dark ? 0x11e6eed3 : 0x69ffffff),
          outlineVariant: Color(dark ? 0x14d1ddbf : 0x16494637),
        );
    final base = ThemeData(useMaterial3: true, colorScheme: colors);
    final feedbackTone = dark ? Colors.white : Colors.black;
    final pressOpacity = dark ? .045 : .035;
    final hoverOpacity = dark ? .025 : .02;
    final focusOpacity = dark ? .12 : .08;
    WidgetStateProperty<Color?> feedback(Color tone) =>
        WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.disabled)) return Colors.transparent;
          if (states.contains(WidgetState.pressed)) {
            return tone.withValues(alpha: pressOpacity);
          }
          if (states.contains(WidgetState.focused)) {
            return tone.withValues(alpha: focusOpacity);
          }
          if (states.contains(WidgetState.hovered)) {
            return tone.withValues(alpha: hoverOpacity);
          }
          return null;
        });
    final overlay = feedback(feedbackTone);
    return base.copyWith(
      extensions: [SailryBrand(color: brand, selection: selection)],
      scaffoldBackgroundColor: background,
      splashFactory: NoSplash.splashFactory,
      splashColor: feedbackTone.withValues(alpha: pressOpacity),
      highlightColor: feedbackTone.withValues(alpha: pressOpacity),
      hoverColor: feedbackTone.withValues(alpha: hoverOpacity),
      focusColor: feedbackTone.withValues(alpha: focusOpacity),
      textTheme: base.textTheme.copyWith(
        bodyLarge: TextStyle(
          fontSize: TypeScale.body,
          height: 1.55,
          color: ink,
        ),
        bodyMedium: TextStyle(
          fontSize: TypeScale.body,
          height: 1.55,
          color: ink,
        ),
        bodySmall: TextStyle(
          fontSize: TypeScale.secondary,
          height: 1.5,
          color: ink,
        ),
        labelLarge: TextStyle(
          fontSize: TypeScale.body,
          height: 1.2,
          color: ink,
        ),
        labelMedium: TextStyle(
          fontSize: TypeScale.secondary,
          height: 1.2,
          color: ink,
        ),
        labelSmall: TextStyle(
          fontSize: TypeScale.caption,
          height: 1.2,
          color: ink,
        ),
        titleLarge: TextStyle(
          fontSize: TypeScale.title,
          height: 1.3,
          fontWeight: FontWeight.w600,
          color: ink,
        ),
        titleMedium: TextStyle(
          fontSize: TypeScale.heading,
          height: 1.45,
          fontWeight: FontWeight.w600,
          color: ink,
        ),
      ),
      iconTheme: IconThemeData(color: colors.onSurfaceVariant, size: 20),
      dividerTheme: DividerThemeData(
        color: colors.outlineVariant,
        space: 1,
        thickness: 1,
      ),
      dialogTheme: DialogThemeData(
        // Dialogs need their own tint as well as the blur supplied by showAppDialog.
        backgroundColor: Color(dark ? 0xb3181a1c : 0xd1ecebe5),
        elevation: 0,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(28),
          side: BorderSide(color: colors.outlineVariant),
        ),
      ),
      cardTheme: CardThemeData(
        elevation: 0,
        margin: EdgeInsets.zero,
        color: colors.surfaceContainer,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(20),
          side: BorderSide(color: colors.outlineVariant),
        ),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: colors.surfaceContainer,
        contentPadding: const EdgeInsets.symmetric(
          horizontal: 14,
          vertical: 12,
        ),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: colors.outline),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: colors.outlineVariant),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(
            color: colors.onSurfaceVariant.withValues(alpha: .5),
          ),
        ),
        disabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: colors.outlineVariant),
        ),
        errorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: colors.error),
        ),
        focusedErrorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: colors.error),
        ),
      ),
      menuButtonTheme: MenuButtonThemeData(
        style:
            MenuItemButton.styleFrom(
              foregroundColor: ink,
              textStyle: TextStyle(
                fontSize: TypeScale.body,
                height: 1.5,
                color: ink,
              ),
              minimumSize: const Size(48, 48),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(10),
              ),
            ).copyWith(
              backgroundColor: WidgetStateProperty.resolveWith(
                (states) => states.contains(WidgetState.focused)
                    ? colors.surfaceContainerHigh
                    : Colors.transparent,
              ),
              overlayColor: overlay,
            ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          minimumSize: const Size(36, 36),
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(12),
          ),
        ).copyWith(overlayColor: feedback(dark ? Colors.black : Colors.white)),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: ink,
          side: BorderSide(color: colors.outline),
          minimumSize: const Size(36, 36),
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(12),
          ),
        ).copyWith(overlayColor: overlay),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: ink,
        ).copyWith(overlayColor: overlay),
      ),
      iconButtonTheme: IconButtonThemeData(
        style: ButtonStyle(overlayColor: overlay),
      ),
      segmentedButtonTheme: SegmentedButtonThemeData(
        style: ButtonStyle(overlayColor: overlay),
      ),
      listTileTheme: ListTileThemeData(
        contentPadding: const EdgeInsets.symmetric(horizontal: 14),
        minTileHeight: 48,
        iconColor: colors.onSurfaceVariant,
        // A chosen row stands on the brand's tint, in its color, rather
        // than carrying a check mark.
        selectedTileColor: selection,
        selectedColor: brand,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        titleTextStyle: TextStyle(fontSize: TypeScale.body, color: ink),
        subtitleTextStyle: TextStyle(
          fontSize: TypeScale.secondary,
          color: colors.onSurfaceVariant,
        ),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: Colors.transparent,
        modalBackgroundColor: Colors.transparent,
        elevation: 0,
        showDragHandle: false,
        dragHandleColor: colors.onSurfaceVariant.withValues(alpha: .35),
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(top: Radius.circular(28)),
        ),
      ),
      chipTheme: base.chipTheme.copyWith(
        side: BorderSide.none,
        backgroundColor: colors.surfaceContainer,
        selectedColor: colors.surfaceContainerHigh,
        labelStyle: TextStyle(fontSize: TypeScale.secondary, color: ink),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
      ),
      tooltipTheme: TooltipThemeData(
        textStyle: TextStyle(
          fontSize: TypeScale.secondary,
          color: colors.surface,
        ),
      ),
      expansionTileTheme: const ExpansionTileThemeData(
        shape: Border(),
        collapsedShape: Border(),
      ),
    );
  }

  // Glass materials follow the mobile design and its accepted refinements.
  static LinearGradient glassFill(BuildContext context, SurfaceKind kind) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    final tint = Theme.of(context).colorScheme.surfaceContainer;
    return LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: switch (kind) {
        SurfaceKind.card || SurfaceKind.navigation =>
          dark
              ? const [Color(0x09ffffff), Color(0x08ffffff)]
              : [Color.alphaBlend(const Color(0x06ffffff), tint), tint],
        SurfaceKind.sheet =>
          dark
              ? const [Color(0xb3181a1c), Color(0xb816181a)]
              : const [Color(0xd1ecebe5), Color(0xd6e9e8e1)],
      },
      stops: const [0, 1],
    );
  }

  static LinearGradient glassEdge(BuildContext context, SurfaceKind kind) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    return LinearGradient(
      begin: Alignment.topCenter,
      end: Alignment.bottomCenter,
      colors: switch (kind) {
        SurfaceKind.card || SurfaceKind.navigation =>
          dark
              ? const [Color(0x1effffff), Color(0x14ffffff), Color(0x0cffffff)]
              : const [Color(0x50ffffff), Color(0x44ffffff), Color(0x38ffffff)],
        SurfaceKind.sheet =>
          dark
              ? const [Color(0x38ffffff), Color(0x24ffffff), Color(0x18ffffff)]
              : const [Color(0xb0ffffff), Color(0x98ffffff), Color(0x80ffffff)],
      },
    );
  }

  static ImageFilter _buildGlassFilter(double blur, double saturation) {
    final blurFilter = ImageFilter.blur(sigmaX: blur, sigmaY: blur);
    if ((saturation - 1.0).abs() < 1e-6) return blurFilter;
    final red = .213 * (1 - saturation);
    final green = .715 * (1 - saturation);
    final blue = .072 * (1 - saturation);
    return ImageFilter.compose(
      outer: ColorFilter.matrix([
        red + saturation,
        green,
        blue,
        0,
        0,
        red,
        green + saturation,
        blue,
        0,
        0,
        red,
        green,
        blue + saturation,
        0,
        0,
        0,
        0,
        0,
        1,
        0,
      ]),
      inner: blurFilter,
    );
  }

  static final _glassFilterLightCard = _buildGlassFilter(18.0, 1.15);
  static final _glassFilterDarkCard = _buildGlassFilter(4.0, 1.0);
  static final _glassFilterLightNav = _buildGlassFilter(20.0, 1.25);
  static final _glassFilterDarkNav = _buildGlassFilter(20.0, 1.0);
  static final _glassFilterLightSheet = _buildGlassFilter(18.0, 1.15);
  static final _glassFilterDarkSheet = _buildGlassFilter(18.0, 1.0);

  static ImageFilter glassFilter(BuildContext context, SurfaceKind kind) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    // Keep card blur subtle while overlays diffuse the content behind them.
    return switch (kind) {
      SurfaceKind.card => dark ? _glassFilterDarkCard : _glassFilterLightCard,
      SurfaceKind.navigation =>
        dark ? _glassFilterDarkNav : _glassFilterLightNav,
      SurfaceKind.sheet =>
        dark ? _glassFilterDarkSheet : _glassFilterLightSheet,
    };
  }

  static Color navigationSelection(BuildContext context) =>
      Theme.of(context).brightness == Brightness.dark
      ? const Color(0x12ffffff)
      : const Color(0x60ffffff);

  static Color userMessageFill(BuildContext context) =>
      Theme.of(context).brightness == Brightness.dark
      ? const Color(0x14ffffff)
      : const Color(0x8cd5d2c9);

  /// Borderless fill for content nested inside a glass card.
  static Color insetFill(BuildContext context) =>
      Theme.of(context).brightness == Brightness.dark
      ? const Color(0x0bffffff)
      : Theme.of(context).colorScheme.surfaceContainerLow;

  static const _glassShadowLightCard = [
    BoxShadow(color: Color(0x04514934), offset: Offset(0, 3), blurRadius: 9),
  ];
  static const _glassShadowDarkCard = [
    BoxShadow(color: Color(0x05000000), offset: Offset(0, 2), blurRadius: 5),
  ];
  static const _glassShadowLightNav = [
    BoxShadow(color: Color(0x1028271b), offset: Offset(0, 8), blurRadius: 25),
  ];
  static const _glassShadowDarkNav = [
    BoxShadow(color: Color(0x18000000), offset: Offset(0, 6), blurRadius: 23),
  ];
  static const _glassShadowSheet = [
    BoxShadow(color: Color(0x20000000), offset: Offset(0, -8), blurRadius: 35),
  ];

  static List<BoxShadow> glassShadow(BuildContext context, SurfaceKind kind) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    return switch (kind) {
      SurfaceKind.card => dark ? _glassShadowDarkCard : _glassShadowLightCard,
      SurfaceKind.navigation =>
        dark ? _glassShadowDarkNav : _glassShadowLightNav,
      SurfaceKind.sheet => _glassShadowSheet,
    };
  }
}
