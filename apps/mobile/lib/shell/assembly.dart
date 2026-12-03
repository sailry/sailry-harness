import 'package:flutter/widgets.dart';

import '../demo/connection.dart';
import '../features/resources/contributions.dart';
import '../features/updates/service.dart';
import '../runtime/preferences.dart';
import '../runtime/session.dart';

class MobileAssembly {
  MobileAssembly({
    required Iterable<MobilePage> pages,
    required this.defaultRoute,
    this.displayName = 'Sailry',
    Iterable<ProjectResourceFeature> resources = const [],
    Map<String, String> legacyBotPortraits = const {},
    this.draftWorkspace,
    this.conversationConfiguration,
    this.conversationSettings,
    this.conversationActions,
    this.groupChatAssociation,
    this.hideSession,
    this.createDemo = DemoConnection.new,
    this.createUpdates,
  }) : pages = List.unmodifiable(pages),
       legacyBotPortraits = Map.unmodifiable(legacyBotPortraits),
       projectResources = ProjectResources(resources) {
    final ids = this.pages.map((page) => page.id).toSet();
    if (ids.length != this.pages.length || ids.contains('')) {
      throw ArgumentError('Mobile page IDs must be nonempty and unique');
    }
    if (!ids.contains(defaultRoute)) {
      throw ArgumentError.value(defaultRoute, 'defaultRoute', 'Not a page ID');
    }
  }

  final List<MobilePage> pages;
  final String defaultRoute;
  final String displayName;

  /// Stored product-specific portrait IDs and their replacements in the gallery.
  final Map<String, String> legacyBotPortraits;
  final ProjectResources projectResources;
  List<ProjectResourceFeature> get resources => projectResources.features;
  final Widget Function(DraftWorkspaceContext)? draftWorkspace;
  final Widget Function(ConversationConfigurationContext)?
  conversationConfiguration;

  /// Optional product-owned settings sheet for specialized sessions (such as
  /// Bot DMs or Group chats). Returning null falls back to the generic sheet.
  final Widget? Function(
    BuildContext context,
    HostConnection host,
    Map<String, dynamic> session,
  )?
  conversationSettings;

  /// Optional extra top-right action buttons for specialized sessions.
  final List<Widget> Function(
    BuildContext context,
    HostConnection host,
    Map<String, dynamic> session,
  )?
  conversationActions;
  final Map<String, dynamic>? Function(Map<String, dynamic> team)?
  groupChatAssociation;

  /// Returns true for product-internal sessions (such as silent automated
  /// pre-review or approval sessions) that should stay hidden from task lists.
  final bool Function(Map<String, dynamic> session)? hideSession;
  final DemoConnectionFactory createDemo;
  final AppUpdates Function()? createUpdates;

  MobilePage? page(String? id) =>
      pages.where((page) => page.id == id).firstOrNull;

  bool hasPage(String? id) => page(id) != null;

  String resolveRoute(String? saved) => page(saved)?.id ?? defaultRoute;
}

class ConversationConfigurationContext {
  const ConversationConfigurationContext({
    required this.host,
    required this.config,
    required this.enabled,
    required this.onChanged,
  });

  final HostConnection host;
  final Map<String, dynamic> config;
  final bool enabled;
  final ValueChanged<Map<String, dynamic>> onChanged;
}

class DraftWorkspaceContext {
  const DraftWorkspaceContext({
    required this.host,
    required this.worktrees,
    required this.selected,
    required this.enabled,
    required this.onChanged,
  });

  final HostConnection host;
  final List<Map<String, dynamic>> worktrees;
  final Map<String, dynamic>? selected;
  final bool enabled;
  final ValueChanged<Map<String, dynamic>> onChanged;
}

class MobileAssemblyScope extends InheritedWidget {
  const MobileAssemblyScope({
    super.key,
    required this.assembly,
    required super.child,
  });

  final MobileAssembly assembly;

  static MobileAssembly? maybeOf(BuildContext context) => context
      .dependOnInheritedWidgetOfExactType<MobileAssemblyScope>()
      ?.assembly;

  @override
  bool updateShouldNotify(MobileAssemblyScope oldWidget) =>
      assembly != oldWidget.assembly;
}

class MobilePage {
  const MobilePage({
    required this.id,
    required this.icon,
    required this.label,
    required this.build,
  });

  final String id;
  final String icon;
  final String label;
  final Widget Function(MobilePageContext) build;
}

typedef OpenTab = void Function(String id, {Object? arguments});
typedef BuildPage = Widget? Function(String id, {Object? arguments});

class MobilePageContext {
  const MobilePageContext({
    required this.preferences,
    required this.updates,
    required this.hasPage,
    required this.openTab,
    required this.buildPage,
    this.arguments,
    this.launchKey,
  });

  final AppPreferences preferences;
  final AppUpdates? updates;
  final bool Function(String) hasPage;
  final OpenTab openTab;
  final BuildPage buildPage;
  final Object? arguments;
  final Key? launchKey;
}
