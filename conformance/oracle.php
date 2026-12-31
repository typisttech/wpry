<?php
$site ??= '/wordpress';
$caseDir ??= "/cases/$case";
require $site . '/wp-load.php';
require_once ABSPATH . 'wp-admin/includes/admin.php';
require_once ABSPATH . 'wp-admin/includes/class-wp-upgrader.php';

if (!WP_Filesystem()) {
    throw new RuntimeException('Cannot initialize WordPress filesystem');
}

// Let core choose the package root, then stop before copying any files.
function package_root($zip) {
    $dir = dirname($zip).'/extracted';
    if (!mkdir($dir)) {
        throw new RuntimeException('Cannot create extraction directory');
    }
    try {
        $result = unzip_file($zip, $dir);
    } catch (ValueError $error) {
        // PHP refuses to open a path with a NUL byte preserved by PclZip.
        if (!str_contains($error->getMessage(), 'null bytes')) {
            throw $error;
        }
        return null;
    }
    if (is_wp_error($result)) {
        if ($result->get_error_code() === 'extract_failed_ziparchive') {
            return $result;
        }
        if (in_array($result->get_error_code(), [
            'incompatible_archive', 'empty_archive_pclzip',
            'copy_failed_ziparchive', 'copy_failed_pclzip',
            'mkdir_failed_ziparchive', 'mkdir_failed_pclzip',
        ], true)) {
            return null;
        }
        throw new RuntimeException($result->get_error_message());
    }

    $upgrader = new WP_Upgrader(new Automatic_Upgrader_Skin());
    $upgrader->generic_strings();
    add_filter('upgrader_source_selection', function ($source) {
        return new WP_Error('selected', $source);
    });
    $result = $upgrader->install_package(['source' => $dir, 'destination' => $dir]);
    if ($result->get_error_code() === 'incompatible_archive_empty') {
        return null;
    }
    if ($result->get_error_code() !== 'selected') {
        throw new RuntimeException($result->get_error_message());
    }
    return $result->get_error_message();
}

function header_fields($kind) {
    $fields = [
        'name' => "$kind name",
        'uri' => "$kind uri",
        'description' => 'description',
        'version' => 'version',
        'author' => 'author',
        'author_uri' => 'author uri',
        'requires_wp' => 'requires at least',
        'requires_php' => 'requires php',
        'license' => 'license',
        'license_uri' => 'license uri',
        'text_domain' => 'text domain',
        'domain_path' => 'domain path',
    ];
    return $fields + ($kind === 'plugin' ? [
        'network' => 'network',
        'update_uri' => 'update uri',
        'requires_plugins' => 'requires plugins',
    ] : [
        'tested_up_to' => 'tested up to',
        'tags' => 'tags',
        'template' => 'template',
    ]);
}

function headers($kind, $input) {
    if (str_ends_with($input, '.zip')) {
        $input = package_root($input);
        if (is_wp_error($input)) {
            return $input->get_error_code();
        }
        if ($input === null) {
            return 'invalid';
        }
    }
    $fields = header_fields($kind);
    if (is_dir($input)) {
        // Core matches labels case-insensitively. Lowercase extra keys retain
        // raw values on the selected plugin even when core converts Network.
        if ($kind === 'plugin') {
            add_filter('extra_plugin_headers', fn($extra) => array_merge($extra, array_values($fields)));
        }
        $checker = $kind === 'plugin' ? new Plugin_Upgrader() : new Theme_Upgrader();
        $checker->generic_strings();
        $result = $checker->check_package(trailingslashit($input));
        if (is_wp_error($result)) {
            return match ($result->get_error_code()) {
                'incompatible_archive_no_plugins', 'incompatible_archive_theme_no_style',
                'incompatible_archive_theme_no_name' => 'missing',
                default => throw new RuntimeException($result->get_error_message()),
            };
        }
        if ($kind === 'plugin') {
            $data = array_map(fn($label) => $checker->new_plugin_data[$label], $fields);
        } else {
            // The theme checker reads only a subset of the stylesheet fields.
            $data = get_file_data(trailingslashit($input).'style.css', $fields);
        }
    } else {
        $data = get_file_data($input, $fields);
    }
    return empty($data['name']) ? 'missing' : array_filter($data, fn($value) => $value !== '');
}

$input = "$caseDir/$filename";
$result = headers($kind, $input);
file_put_contents("$caseDir/result.json", json_encode([
    'libzip' => ZipArchive::LIBZIP_VERSION,
    'php' => PHP_VERSION,
    'versions' => [get_bloginfo('version'), PHP_MAJOR_VERSION . '.' . PHP_MINOR_VERSION],
    'pcl_zip' => class_exists('PclZip', false),
    'result' => is_array($result) ? $result : null,
    'error' => is_string($result) ? $result : '',
], JSON_THROW_ON_ERROR));
