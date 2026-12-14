package app.modules.apkupdate

import android.content.Intent
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import dev.mygo.Native
import java.io.File

fun makeInstaller(): Installer = AndroidInstaller()

@Suppress("DEPRECATION")
private class AndroidInstaller : Installer {
    private val app get() = Native.context
    override fun cache(): String = File(app.cacheDir, "updates").canonicalPath

    private fun localFile(path: String): File {
        val file = File(path).canonicalFile
        require(file.isFile && file.parent == cache() && file.extension == "apk")
        return file
    }

    private fun signers(info: PackageInfo) = if (Build.VERSION.SDK_INT >= 28) {
        info.signingInfo?.apkContentsSigners?.toSet().orEmpty()
    } else info.signatures?.toSet().orEmpty()

    private fun code(info: PackageInfo): Long = if (Build.VERSION.SDK_INT >= 28) {
        info.longVersionCode
    } else info.versionCode.toLong()

    override fun verify(path: String, tag: String) {
        val flags = if (Build.VERSION.SDK_INT >= 28) PackageManager.GET_SIGNING_CERTIFICATES else PackageManager.GET_SIGNATURES
        val pm = app.packageManager
        val current = pm.getPackageInfo(app.packageName, flags)
        val next = requireNotNull(pm.getPackageArchiveInfo(localFile(path).path, flags))
        require(next.packageName == app.packageName && "v${next.versionName}" == tag)
        val parts = tag.removePrefix("v").split(".")
        require(parts.size == 3 && parts.all { it.toLongOrNull() != null })
        val expectedCode = parts.fold(0L) { n, part -> n * 100 + part.toLong() }
        require(code(next) == expectedCode && code(next) > code(current))
        val expected = signers(current)
        require(expected.isNotEmpty() && expected == signers(next))
    }

    override fun present(path: String): Boolean {
        val activity = requireNotNull(Native.activity)
        if (!app.packageManager.canRequestPackageInstalls()) {
            activity.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${app.packageName}")))
            return false
        }
        val uri = FileProvider.getUriForFile(app, app.packageName + ".mygo.files", localFile(path))
        activity.startActivity(Intent(Intent.ACTION_VIEW)
            .setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
        return true
    }
}
