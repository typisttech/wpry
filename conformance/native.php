<?php
// Run the same WordPress checks in a fresh Linux PHP process per case.
[$script, $site, $caseDir, $kind, $filename] = $argv;
if (PHP_MAJOR_VERSION !== 8 || PHP_MINOR_VERSION !== 5 ||
    version_compare(ZipArchive::LIBZIP_VERSION, '1.11.3', '<')) {
    throw new RuntimeException('Use PHP 8.5 with libzip 1.11.3 or newer.');
}
define('DISABLE_WP_CRON', true);
define('FS_METHOD', 'direct');
$_SERVER['HTTP_HOST'] = 'localhost';
require __DIR__ . '/oracle.php';
if (get_bloginfo('version') !== '7.2') {
    throw new RuntimeException('Use WordPress 7.2.');
}
