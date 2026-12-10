import 'app_link_location_stub.dart'
    if (dart.library.html) 'app_link_location_web.dart';
import 'pairing/pairing_link.dart';

/// A place in the app that a link opens:
/// `<server>/app/open/<section>[/<page>][/<focus>]`. The server builds these
/// (server/services/settings/app_links.js), so the assistant can send one in
/// chat or over a messaging platform. A settings link names a page and,
/// optionally, the setting to scroll to; an integration link names the
/// integration to open.
class AppLink {
  const AppLink({required this.section, this.page, this.focus});

  final String section;
  final String? page;
  final String? focus;

  /// The link [uri] carries, or null when it is not an app link.
  static AppLink? tryParse(Uri uri) {
    final segments = uri.pathSegments
        .where((segment) => segment.isNotEmpty)
        .toList(growable: false);
    if (segments.length < 3 || segments[0] != 'app' || segments[1] != 'open') {
      return null;
    }
    final rest = segments.sublist(3);
    // A model writing a link by hand may put the focus in the fragment.
    final fragment = uri.fragment.isEmpty ? null : uri.fragment;
    if (segments[2] == 'settings') {
      return AppLink(
        section: segments[2],
        page: rest.elementAtOrNull(0),
        focus: rest.elementAtOrNull(1) ?? fragment,
      );
    }
    return AppLink(
      section: segments[2],
      focus: rest.elementAtOrNull(0) ?? fragment,
    );
  }
}

/// The app link the web app was opened at, if any. Taking it resets the
/// address to the app's root, so a reload starts where people expect.
AppLink? takeLaunchAppLink() {
  final location = launchLocation();
  final link = location == null ? null : AppLink.tryParse(location);
  if (link != null) resetLaunchLocation();
  return link;
}

/// The pairing code of a web app opened at `…/app/pair?code=…` (a QR pairing
/// link opened in a browser instead of the app), if any.
String? launchPairCode() => pairCodeFromLaunchUri(launchLocation());

/// The login token a web address carries, or null for anything that is not
/// the app root. Keeping this pure lets the launch parser be tested on every
/// platform.
String? loginTokenFromLaunchUri(Uri? uri) {
  if (uri == null) return null;
  final segments = uri.pathSegments
      .where((segment) => segment.isNotEmpty)
      .toList(growable: false);
  if (segments.length != 1 || segments.single != 'app') return null;
  final token = (uri.queryParameters['login'] ?? '').trim();
  return token.isEmpty ? null : token;
}

/// The single-use login token of an admin-created sign-in link, if the web
/// app was opened at one. Taking it removes the token from the address bar.
String? takeLaunchLoginToken() {
  final token = loginTokenFromLaunchUri(launchLocation());
  if (token != null) resetLaunchLocation();
  return token;
}

/// Leaves a launch address such as the pairing page for the app's root.
void leaveLaunchLocation() => resetLaunchLocation();
