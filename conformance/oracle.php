<?php

declare(strict_types=1);

if ($argc !== 4
    || !in_array($argv[1], ['plugin', 'theme'], true)
    || !in_array($argv[2], ['zip', 'dir', 'file'], true)
) {
    fwrite(STDERR, "Usage: php oracle.php plugin|theme zip|dir|file PATH\n");
    exit(2);
}

ini_set('display_errors', 'stderr');
ini_set('log_errors', '0');

// Load the core APIs used for extraction and discovery without starting a site.
define('ABSPATH', '/wordpress/');
define('WPINC', 'wp-includes');
define('FS_METHOD', 'direct');
foreach ([
    'compat.php',
    'load.php',
    'plugin.php',
    'functions.php',
    'formatting.php',
    'default-constants.php',
    'class-wp-error.php',
    'pomo/translations.php',
    'l10n.php',
] as $file) {
    require ABSPATH . WPINC . '/' . $file;
}
wp_initial_constants();
define('WP_PLUGIN_DIR', WP_CONTENT_DIR . '/plugins');
define('WPMU_PLUGIN_DIR', WP_CONTENT_DIR . '/mu-plugins');
define('WP_LANG_DIR', WP_CONTENT_DIR . '/languages');
$GLOBALS['wp_plugin_paths'] = [];

foreach (['file.php', 'plugin.php', 'class-wp-upgrader.php'] as $file) {
    require_once ABSPATH . 'wp-admin/includes/' . $file;
}
if (!class_exists(ZipArchive::class, false) || !WP_Filesystem()) {
    throw new RuntimeException('WordPress requires ZipArchive and a direct filesystem.');
}

/** Read the headers shared by WPry and core before display and type conversion. */
function read_headers(string $kind, string $file): array
{
    $shared = [
        'description' => 'Description',
        'version' => 'Version',
        'requires_wp' => 'Requires at least',
        'requires_php' => 'Requires PHP',
        'author' => 'Author',
        'author_uri' => 'Author URI',
        'text_domain' => 'Text Domain',
        'domain_path' => 'Domain Path',
    ];
    $specific = $kind === 'plugin'
        ? [
            'name' => 'Plugin Name',
            'uri' => 'Plugin URI',
            'network' => 'Network',
            'update_uri' => 'Update URI',
            'requires_plugins' => 'Requires Plugins',
        ]
        : [
            'name' => 'Theme Name',
            'uri' => 'Theme URI',
            'template' => 'Template',
            'tags' => 'Tags',
        ];

    return array_filter(get_file_data($file, $shared + $specific, $kind), static fn ($value) => $value !== '');
}

/** Capture the root chosen by the upgrader and stop before it copies any files. */
function select_zip_root(string $extraction): ?string
{
    $skin = new class extends WP_Upgrader_Skin {
        public function feedback($feedback, ...$args)
        {
        }
    };
    $upgrader = new WP_Upgrader($skin);
    $upgrader->generic_strings();
    $selected = null;
    $capture = static function ($source) use (&$selected) {
        $selected = $source;
        return new WP_Error('oracle_source_selected');
    };

    add_filter('upgrader_source_selection', $capture);
    try {
        $result = $upgrader->install_package(['source' => $extraction, 'destination' => $extraction]);
    } finally {
        remove_filter('upgrader_source_selection', $capture);
    }
    $error = is_wp_error($result) ? $result->get_error_code() : '';
    return match ($error) {
        'oracle_source_selected' => $selected,
        'incompatible_archive_empty' => null,
        default => throw new RuntimeException("Unexpected package root selection result ($error)."),
    };
}

/** Ask the real package checker which header file it discovers. */
function discover_header(string $kind, string $source): ?string
{
    $selected = null;
    $upgrader = $kind === 'plugin' ? new Plugin_Upgrader() : new Theme_Upgrader();
    $upgrader->generic_strings();

    if ($kind === 'plugin') {
        // The plugin checker stops at the first header it accepts. Observe the
        // filename of its last read because the checker stores only the data.
        $capture = static function ($headers) use (&$selected) {
            foreach (debug_backtrace(0) as $frame) {
                if ($frame['function'] === 'get_file_data') {
                    $selected = $frame['args'][0];
                    break;
                }
            }
            return $headers;
        };
        add_filter('extra_plugin_headers', $capture);
        try {
            $result = $upgrader->check_package($source);
        } finally {
            remove_filter('extra_plugin_headers', $capture);
        }
    } else {
        $selected = $source . 'style.css';
        $result = $upgrader->check_package($source);
    }

    $error = is_wp_error($result) ? $result->get_error_code() : '';
    return match ($error) {
        'incompatible_archive_no_plugins', 'incompatible_archive_theme_no_style',
        'incompatible_archive_theme_no_name' => null,
        // These checks occur after header discovery.
        '', 'incompatible_archive_theme_no_index', 'incompatible_php_required_version',
        'incompatible_wp_required_version' => $selected
            ?? throw new RuntimeException('Package checker returned without reading a header file.'),
        default => throw new RuntimeException("Unexpected header discovery result ($error)."),
    };
}

function remove_extraction(string $directory): void
{
    $entries = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($directory, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::CHILD_FIRST
    );
    foreach ($entries as $entry) {
        if ($entry->isDir() && !$entry->isLink()) {
            rmdir($entry->getPathname());
        } else {
            unlink($entry->getPathname());
        }
    }
    rmdir($directory);
}

function scan(string $kind, string $mode, string $input): array
{
    $root = '.';
    $fallback = false;
    $extraction = null;
    try {
        if ($mode === 'zip') {
            if (!is_file($input) || !is_readable($input)) {
                throw new RuntimeException("Cannot read ZIP fixture ($input).");
            }
            $directory = sys_get_temp_dir() . '/wpry-' . bin2hex(random_bytes(8));
            if (!mkdir($directory, 0700)) {
                throw new RuntimeException('Cannot create a ZIP extraction directory.');
            }
            $extraction = $directory;

            $result = unzip_file($input, $extraction);
            // PclZip is loaded lazily when unzip_file() takes the fallback path.
            $fallback = class_exists('PclZip', false);
            if ($result === true) {
                $source = select_zip_root($extraction);
            } elseif (is_wp_error($result)) {
                $error = $result->get_error_code();
                $source = match ($error) {
                    'incompatible_archive', 'empty_archive_pclzip', 'stat_failed_ziparchive',
                    'extract_failed_ziparchive' => null,
                    default => throw new RuntimeException("WordPress ZIP extraction failed ($error)."),
                };
            } else {
                throw new RuntimeException('Unexpected ZIP extraction result of type ' . get_debug_type($result) . '.');
            }
            if ($source === null) {
                return ['outcome' => 'invalid', 'headers' => (object) [], 'file' => '', 'root' => $root, 'fallback' => $fallback];
            }
            $relative = rtrim(substr($source, strlen($extraction) + 1), '/');
            $root = $relative === '' ? '.' : $relative;
        } elseif ($mode === 'dir') {
            $source = rtrim($input, '/') . '/';
        }

        $selected = $mode === 'file' ? $input : discover_header($kind, $source);
        $headers = $selected === null ? [] : read_headers($kind, $selected);
        if (isset($headers['name'])) {
            $outcome = 'found';
            $file = basename($selected);
        } else {
            $outcome = 'missing';
            $headers = [];
            $file = '';
        }
        return ['outcome' => $outcome, 'headers' => (object) $headers, 'file' => $file, 'root' => $root, 'fallback' => $fallback];
    } finally {
        if ($extraction !== null) {
            remove_extraction($extraction);
        }
    }
}

echo json_encode(scan($argv[1], $argv[2], $argv[3]), JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE), "\n";
