<?php
require '/wordpress/wp-load.php';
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
    $result = unzip_file($zip, $dir);
    if (is_wp_error($result)) {
        if ($result->get_error_code() === 'incompatible_archive') {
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
    if ($result->get_error_code() !== 'selected') {
        throw new RuntimeException($result->get_error_message());
    }
    return $result->get_error_message();
}

function headers($kind, $input) {
    if (str_ends_with($input, '.zip')) {
        $input = package_root($input);
        if ($input === null) {
            return 'invalid';
        }
    }
    if (is_dir($input)) {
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
        $data = $kind === 'plugin' ? $checker->new_plugin_data : $checker->new_theme_data;
    } else {
        $data = get_file_data($input, ['Name' => ucfirst($kind).' Name', 'Version' => 'Version']);
    }
    return empty($data['Name']) ? 'missing' : ['name' => $data['Name'], 'version' => $data['Version']];
}

$input = "/cases/$case/$filename";
$result = headers($kind, $input);
file_put_contents("/cases/$case/result.json", json_encode([
    'versions' => [get_bloginfo('version'), PHP_VERSION, ZipArchive::LIBZIP_VERSION],
    'fallback' => class_exists('PclZip', false),
    'result' => $result,
], JSON_THROW_ON_ERROR));
