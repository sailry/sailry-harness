import 'package:flutter/material.dart';
import '../../runtime/session.dart';
import 'live/tasks.dart';

class TasksPage extends StatelessWidget {
  const TasksPage({
    super.key,
    this.initialFilter = 'all',
    this.sessionsOnly = false,
    this.titleKey,
    this.showHostStatus = true,
  });
  final String initialFilter;
  final bool sessionsOnly;
  final String? titleKey;
  final bool showHostStatus;
  @override
  Widget build(BuildContext context) => LiveTasksPage(
    session: AppSession.of(context),
    initialFilter: initialFilter,
    sessionsOnly: sessionsOnly,
    titleKey: titleKey,
    showHostStatus: showHostStatus,
  );
}
