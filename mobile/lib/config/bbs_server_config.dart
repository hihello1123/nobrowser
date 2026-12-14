class BbsServerConfig {
  const BbsServerConfig._();

  static const String host = String.fromEnvironment(
    'BBS_HOST',
    defaultValue: '172.253.0.6',
  );

  static const int port = int.fromEnvironment(
    'BBS_PORT',
    defaultValue: 2222,
  );
}
