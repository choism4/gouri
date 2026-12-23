// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/project.rs.
//
// Explicit Go adaptations:
//   - rustup target installation is retired (skipTargetsInstall is ignored).
//   - By default (UseUpstreamGradleHooks == false), RustPlugin.kt and
//     BuildTask.kt are rendered from the Go ABI build hook templates below,
//     keeping the "rust" plugin ID, TASK_GROUP, "abi" flavor dimension, and
//     all rustBuild{Universal,Arm64,X86_64}{Debug,Release} task names while
//     limiting default ABIs to arm64-v8a and x86_64. The hook passes only
//     GOURI_ANDROID_* variables to the CLI; the CLI command applies
//     GOOS=android, GOARCH, CGO_ENABLED=1, CGO_LDFLAGS (-Wl,-z,max-page-size=16384),
//     and CC solely to the `go build -buildmode=c-shared` subprocess.
//   - Set UseUpstreamGradleHooks = true to render the verbatim upstream
//     RustPlugin.kt and BuildTask.kt templates (used by differential parity tests).

package android

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/templates"
)

// goRustPluginTemplate keeps the upstream plugin ID ("rust"), TASK_GROUP,
// abi flavor dimension, universal + per-ABI flavors, and task naming wired to
// merge<Arch><Profile>JniLibFolders, narrowed to the two 16 KiB-supported Go ABIs.
const goRustPluginTemplate = `import com.android.build.api.dsl.ApplicationExtension
import org.gradle.api.DefaultTask
import org.gradle.api.Plugin
import org.gradle.api.Project
import org.gradle.kotlin.dsl.configure
import org.gradle.kotlin.dsl.get

const val TASK_GROUP = "rust"

open class Config {
    lateinit var rootDirRel: String
}

open class RustPlugin : Plugin<Project> {
    private lateinit var config: Config

    override fun apply(project: Project) = with(project) {
        config = extensions.create("rust", Config::class.java)

        val defaultAbiList = listOf("arm64-v8a", "x86_64")
        val abiList = (findProperty("abiList") as? String)?.split(',') ?: defaultAbiList

        val defaultArchList = listOf("arm64", "x86_64")
        val archList = (findProperty("archList") as? String)?.split(',') ?: defaultArchList

        val targetsList = (findProperty("targetList") as? String)?.split(',') ?: listOf("aarch64", "x86_64")

        extensions.configure<ApplicationExtension> {
            @Suppress("UnstableApiUsage")
            flavorDimensions.add("abi")
            productFlavors {
                create("universal") {
                    dimension = "abi"
                    ndk {
                        abiFilters += abiList
                    }
                }
                defaultArchList.forEachIndexed { index, arch ->
                    create(arch) {
                        dimension = "abi"
                        ndk {
                            abiFilters.add(defaultAbiList[index])
                        }
                    }
                }
            }
        }

        afterEvaluate {
            for (profile in listOf("debug", "release")) {
                val profileCapitalized = profile.replaceFirstChar { it.uppercase() }
                val buildTask = tasks.maybeCreate(
                    "rustBuildUniversal$profileCapitalized",
                    DefaultTask::class.java
                ).apply {
                    group = TASK_GROUP
                    description = "Build Go native library in $profile mode for all targets"
                }

                tasks["mergeUniversal${profileCapitalized}JniLibFolders"].dependsOn(buildTask)

                for (targetPair in targetsList.withIndex()) {
                    val targetName = targetPair.value
                    val targetArch = archList[targetPair.index]
                    val targetArchCapitalized = targetArch.replaceFirstChar { it.uppercase() }
                    val targetBuildTask = project.tasks.register(
                        "rustBuild$targetArchCapitalized$profileCapitalized",
                        BuildTask::class.java
                    ) {
                        group = TASK_GROUP
                        description = "Build Go native library in $profile mode for $targetArch"
                        rootDirRel = config.rootDirRel
                        projectDir = project.projectDir.path
                        target = targetName
                        release = profile == "release"
                    }

                    buildTask.dependsOn(targetBuildTask)
                    tasks["merge$targetArchCapitalized${profileCapitalized}JniLibFolders"].dependsOn(
                        targetBuildTask
                    )
                }
            }
        }
    }
}
`

// goBuildTaskTemplate replaces the Rust CLI invocation with a Go c-shared build
// hook while preserving BuildTask inputs and Windows extension fallbacks.
// Only GOURI_ANDROID_* variables are passed to the CLI so host tools never
// inherit GOOS=android; the CLI applies Go cross-compile env vars and CC only
// to the `go build -buildmode=c-shared` subprocess.
const goBuildTaskTemplate = `import java.io.File
import org.apache.tools.ant.taskdefs.condition.Os
import org.gradle.api.DefaultTask
import org.gradle.api.GradleException
import org.gradle.api.logging.LogLevel
import org.gradle.api.tasks.Input
import org.gradle.api.tasks.TaskAction
import javax.inject.Inject
import org.gradle.process.ExecOperations

abstract class BuildTask : DefaultTask() {
    @get:Inject
    abstract val execOperations: ExecOperations

    @Input
    var rootDirRel: String? = null
    @Input
    var projectDir: String? = null
    @Input
    var target: String? = null
    @Input
    var release: Boolean? = null

    @TaskAction
    fun assemble() {
        val executable = "{{go-tauri-binary}}"
        try {
            runGoBuild(executable)
        } catch (e: Exception) {
            if (Os.isFamily(Os.FAMILY_WINDOWS)) {
                val fallbacks = listOf(
                    "$executable.exe",
                    "$executable.cmd",
                    "$executable.bat",
                )

                var lastException: Exception = e
                for (fallback in fallbacks) {
                    try {
                        runGoBuild(fallback)
                        return
                    } catch (fallbackException: Exception) {
                        lastException = fallbackException
                    }
                }
                throw lastException
            } else {
                throw e
            }
        }
    }

    fun runGoBuild(executable: String) {
        val rootDirRel = rootDirRel ?: throw GradleException("rootDirRel cannot be null")
        val target = target ?: throw GradleException("target cannot be null")
        val release = release ?: throw GradleException("release cannot be null")
        val abi = when (target) {
            "aarch64", "aarch64-linux-android" -> "arm64-v8a"
            "x86_64", "x86_64-linux-android" -> "x86_64"
            else -> throw GradleException("Unsupported Go Android target: $target")
        }
        val args = listOf({{go-tauri-binary-args}})

        execOperations.exec {
            workingDir(File(projectDir, rootDirRel))
            executable(executable)
            environment("GOURI_ANDROID_TARGET", target)
            environment("GOURI_ANDROID_ABI", abi)
            environment("GOURI_ANDROID_RELEASE", release.toString())
            args(args)
            if (logger.isEnabled(LogLevel.DEBUG)) {
                args("-vv")
            } else if (logger.isEnabled(LogLevel.INFO)) {
                args("-v")
            }
            if (release) {
                args("--release")
            }
            args(listOf("--target", target))
        }.assertNormalExitValue()
    }
}
`

// GenerateOptions controls optional behaviors of Generate.
type GenerateOptions struct {
	// SkipTargetsInstall is retained for upstream signature parity; rustup is retired.
	SkipTargetsInstall bool
	// UseUpstreamGradleHooks renders the verbatim upstream RustPlugin.kt and BuildTask.kt
	// templates instead of the Go ABI build hooks (used for differential parity tests).
	UseUpstreamGradleHooks bool
	// ReportOut receives asset-pack action request reports (optional).
	ReportOut io.Writer
	// GOOS allows cross-OS deterministic testing (defaults to runtime.GOOS).
	GOOS string
	// Println receives the upstream progress line (optional).
	Println func(string)
	// TemplateFS overrides the embedded templates/mobile/android filesystem (optional).
	TemplateFS fs.FS
	// beforeCreateFile is an unexported hook used by tests to simulate interrupted runs.
	beforeCreateFile func(relPath string) error
	// renameFile is an unexported hook used by tests to inject rename failures during migration.
	renameFile func(oldPath, newPath string) error
}

// Generate translates tauri-cli 2.12.6 src/mobile/android/project.rs::generate.
func Generate(
	cfg *cmandroid.Config,
	metadata *cmandroid.Metadata,
	hbs *handlebars.Registry,
	data *helpers.JsonMap,
	wrapper util.TextWrapper,
	opts GenerateOptions,
) error {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if opts.Println != nil {
		opts.Println("Generating Android Studio project...")
	}
	dest := cfg.ProjectDir()
	assetPacks := metadata.GetAssetPacks()
	allTargets := cmandroid.All()

	abiList := make([]string, len(allTargets))
	targetList := make([]string, len(allTargets))
	archList := make([]string, len(allTargets))
	for i, t := range allTargets {
		abiList[i] = t.ABI
		targetList[i] = t.Key
		archList[i] = t.Arch
	}

	rootDirRel := cmos.ReplacePathSeparatorForOS(
		util.RelativizePathForOS(
			cfg.App().RootDir(),
			filepath.Join(cfg.ProjectDir(), cfg.App().NameSnake()),
			goos,
		),
		goos,
	)

	data.Insert("root-dir-rel", rootDirRel)
	data.Insert("root-dir", cfg.App().RootDir())
	data.Insert("abi-list", abiList)
	data.Insert("target-list", targetList)
	data.Insert("arch-list", archList)
	data.Insert("android-app-plugins", optStringSlice(metadata.GetAppPlugins()))
	data.Insert("android-project-dependencies", optStringSlice(metadata.GetProjectDependencies()))
	data.Insert("android-app-dependencies", optStringSlice(metadata.GetAppDependencies()))
	data.Insert("android-app-dependencies-platform", optStringSlice(metadata.GetAppDependenciesPlatform()))
	data.Insert(
		"has-code",
		len(metadata.GetProjectDependencies()) > 0 ||
			len(metadata.GetAppDependencies()) > 0 ||
			len(metadata.GetAppDependenciesPlatform()) > 0,
	)
	data.Insert("has-asset-packs", len(assetPacks) > 0)
	packNames := make([]string, len(assetPacks))
	for i, p := range assetPacks {
		packNames[i] = p.Name
	}
	data.Insert("asset-packs", packNames)
	data.Insert("windows", goos == "windows")

	identifier := strings.ReplaceAll(cfg.App().Identifier(), ".", "/")
	packagePath := "java/" + identifier
	data.Insert("package-path", packagePath)

	tmplFS := opts.TemplateFS
	if tmplFS == nil {
		sub, err := fs.Sub(templates.Mobile, "mobile/android")
		if err != nil {
			return fmt.Errorf("failed to open embedded android templates: %w", err)
		}
		tmplFS = sub
	}
	// Preflight RustPlugin.kt and populate Kotlin-escaped Go hook fields before
	// rendering any file so a user-modified or read-only RustPlugin.kt never
	// leaves BuildTask.kt half-converted.
	replaceRustPlugin := false
	if !opts.UseUpstreamGradleHooks {
		inner := data.Inner()
		if v, ok := inner.Get("tauri-binary"); ok {
			if sv, ok := v.(handlebars.StringValue); ok {
				data.Insert("go-tauri-binary", escapeKotlinString(string(sv)))
			}
		}
		if v, ok := inner.Get("tauri-binary-args"); ok {
			data.Insert("go-tauri-binary-args", kotlinQuotedArgList(v))
		}
		rustPluginRel := "buildSrc/src/main/kotlin/RustPlugin.kt"
		rustPluginOut := resolveOutPath(rustPluginRel, dest, packagePath)
		if existing, err := os.ReadFile(rustPluginOut); err == nil {
			upstreamTmpl, err := fs.ReadFile(tmplFS, rustPluginRel)
			if err != nil {
				return fmt.Errorf("failed to read upstream RustPlugin.kt template: %w", err)
			}
			renderedUpstream, err := hbs.RenderTemplate(string(upstreamTmpl), data.Inner())
			if err != nil {
				return fmt.Errorf("failed to render upstream RustPlugin.kt template: %w", err)
			}
			switch {
			case string(existing) == goRustPluginTemplate:
				// Already matches the Go hook template; leave as-is.
			case string(existing) == renderedUpstream:
				target, err := resolveSymlinkTarget(rustPluginOut)
				if err != nil {
					return err
				}
				f, err := os.OpenFile(target, os.O_WRONLY, 0)
				if err != nil {
					return fmt.Errorf("cannot update upstream %s: %w", rustPluginOut, err)
				}
				_ = f.Close()
				replaceRustPlugin = true
			default:
				return fmt.Errorf("refusing to overwrite modified %s: it matches neither the Go ABI hook nor the known upstream Tauri template; delete or update it before re-running init", rustPluginOut)
			}
		} else if !os.IsNotExist(err) {
			return err
		}

		tmplFS = hookOverrideFS{
			base: tmplFS,
			overrides: map[string][]byte{
				"buildSrc/src/main/kotlin/RustPlugin.kt": []byte(goRustPluginTemplate),
				"buildSrc/src/main/kotlin/BuildTask.kt":  []byte(goBuildTaskTemplate),
			},
		}
	}

	createdDirs := make(map[string]struct{})
	stagedPair := make(map[string][]byte)
	err := helpers.RenderWithGenerator(hbs, data.Inner(), tmplFS, ".", dest, func(relPath string) (io.WriteCloser, error) {
		if opts.beforeCreateFile != nil {
			if err := opts.beforeCreateFile(relPath); err != nil {
				return nil, err
			}
		}
		if replaceRustPlugin {
			base := path.Base(strings.ReplaceAll(relPath, `\`, "/"))
			if base == "BuildTask.kt" || base == "RustPlugin.kt" {
				return &bufferCaptureCloser{onClose: func(b []byte) { stagedPair[base] = b }}, nil
			}
		}
		return generateOutFile(relPath, dest, packagePath, createdDirs, goos)
	})
	if err != nil {
		return fmt.Errorf("failed to process template: %w", err)
	}
	if replaceRustPlugin {
		btPath := resolveOutPath("buildSrc/src/main/kotlin/BuildTask.kt", dest, packagePath)
		rpPath := resolveOutPath("buildSrc/src/main/kotlin/RustPlugin.kt", dest, packagePath)
		if err := replaceHookPair(btPath, stagedPair["BuildTask.kt"], rpPath, stagedPair["RustPlugin.kt"], opts.renameFile); err != nil {
			return err
		}
	}

	if len(assetPacks) > 0 && opts.ReportOut != nil {
		report := util.ReportActionRequest(
			`When running from Android Studio, you must first set your deployment option to "APK from app bundle".`,
			`Android Studio will not be able to find your asset packs otherwise. The option can be found under "Run > Edit Configurations > Deploy".`,
		)
		_ = report.WriteTo(wrapper, opts.ReportOut)
	}

	sourceDest := filepath.Join(dest, "app")
	for _, source := range metadata.GetAppSources() {
		sourceSrc := filepath.Join(cfg.App().RootDir(), source)
		sourceFile := filepath.Base(sourceSrc)
		if sourceFile == "." || sourceFile == string(filepath.Separator) || sourceFile == "" {
			return fmt.Errorf("asset source %s is invalid", sourceSrc)
		}
		if err := copySingleFile(sourceSrc, filepath.Join(sourceDest, sourceFile)); err != nil {
			return fmt.Errorf("failed to copy asset %s: %w", sourceSrc, err)
		}
	}

	mainDir := util.PrefixPathForOS(dest, "app/src/main/", goos)
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", mainDir, err)
	}
	assetDir := filepath.Join(mainDir, app.DefaultAssetDir)
	if info, err := os.Stat(assetDir); err != nil || !info.IsDir() {
		if err := os.MkdirAll(assetDir, 0o755); err != nil {
			return fmt.Errorf("failed to create asset dir %s: %w", assetDir, err)
		}
	}
	return nil
}

// optStringSlice matches Option<Vec<String>> in serde: empty/nil becomes nil (JSON null),
// so Handlebars {{#each}} and falsy checks match upstream metadata.
func optStringSlice(s []string) any {
	if s == nil {
		return nil
	}
	return s
}

func resolveOutPath(relPath, dest, packagePath string) string {
	slashPath := path.Clean(strings.ReplaceAll(relPath, `\`, "/"))
	parts := strings.Split(slashPath, "/")
	if len(parts) > 0 {
		root := parts[0]
		rest := strings.Join(parts[1:], "/")
		if (root == "app" || root == "buildSrc") && path.Ext(slashPath) == ".kt" {
			if after, ok := strings.CutPrefix(rest, "src/main/"); ok {
				parent := path.Dir(after)
				fileName := path.Base(after)
				if parent == "." {
					parent = ""
				}
				return filepath.Join(dest, root, "src/main", filepath.FromSlash(packagePath), filepath.FromSlash(parent), fileName)
			}
		}
	}
	return filepath.Join(dest, filepath.FromSlash(slashPath))
}

func generateOutFile(
	relPath string,
	dest string,
	packagePath string,
	createdDirs map[string]struct{},
	goos string,
) (io.WriteCloser, error) {
	outPath := resolveOutPath(relPath, dest, packagePath)
	parent := filepath.Dir(outPath)
	if _, ok := createdDirs[parent]; !ok {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, err
		}
		createdDirs[parent] = struct{}{}
	}

	mode := os.FileMode(0o644)
	if goos != "windows" && filepath.Base(outPath) == "gradlew" {
		mode = 0o755
	}

	if filepath.Base(outPath) == "BuildTask.kt" {
		return &writeIfChangedCloser{path: outPath, mode: mode}, nil
	}
	// os.Stat follows symlinks (matching Rust path.exists()), so a dangling
	// symlink is treated as nonexistent and its target is created atomically.
	if _, err := os.Stat(outPath); err == nil {
		// File already exists: leave user edits and read-only files untouched.
		return nil, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return &atomicCreateCloser{path: outPath, mode: mode}, nil
}

func kotlinQuotedArgList(raw handlebars.Value) string {
	arr, ok := raw.(handlebars.ArrayValue)
	if !ok {
		return ""
	}
	quoted := make([]string, 0, len(arr))
	for _, elem := range arr {
		if sv, ok := elem.(handlebars.StringValue); ok {
			quoted = append(quoted, `"`+escapeKotlinString(string(sv))+`"`)
		}
	}
	return strings.Join(quoted, ", ")
}

type atomicCreateCloser struct {
	path string
	mode os.FileMode
	buf  bytes.Buffer
}

func (a *atomicCreateCloser) Write(p []byte) (int, error) {
	return a.buf.Write(p)
}

func (a *atomicCreateCloser) Close() error {
	target, err := resolveSymlinkTarget(a.path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".gouri-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(a.mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(a.buf.Bytes()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

type bufferCaptureCloser struct {
	buf     bytes.Buffer
	onClose func([]byte)
}

func (b *bufferCaptureCloser) Write(p []byte) (int, error) {
	return b.buf.Write(p)
}

func (b *bufferCaptureCloser) Close() error {
	if b.onClose != nil {
		b.onClose(append([]byte(nil), b.buf.Bytes()...))
	}
	return nil
}

func stageTempFile(target string, content []byte, mode os.FileMode) (string, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".gouri-tmp-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

// replaceHookPair stages both BuildTask.kt and RustPlugin.kt to temporary files
// before renaming either one. If the second rename fails, it restores the first
// file from its previous bytes; if restoring also fails, the returned error names
// both files and states that a second run repairs them.
func replaceHookPair(btPath string, btNew []byte, rpPath string, rpNew []byte, renameFn func(string, string) error) error {
	if renameFn == nil {
		renameFn = os.Rename
	}
	btTarget, err := resolveSymlinkTarget(btPath)
	if err != nil {
		return err
	}
	rpTarget, err := resolveSymlinkTarget(rpPath)
	if err != nil {
		return err
	}

	btExists := false
	btMode := os.FileMode(0o644)
	var btOld []byte
	if info, err := os.Stat(btTarget); err == nil {
		btExists = true
		btMode = info.Mode().Perm()
		f, err := os.OpenFile(btTarget, os.O_WRONLY, 0)
		if err != nil {
			return fmt.Errorf("cannot update %s: %w", btPath, err)
		}
		_ = f.Close()
		btOld, err = os.ReadFile(btTarget)
		if err != nil {
			return fmt.Errorf("failed to read %s for rollback: %w", btPath, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	rpMode := os.FileMode(0o644)
	if info, err := os.Stat(rpTarget); err == nil {
		rpMode = info.Mode().Perm()
		f, err := os.OpenFile(rpTarget, os.O_WRONLY, 0)
		if err != nil {
			return fmt.Errorf("cannot update %s: %w", rpPath, err)
		}
		_ = f.Close()
	} else if !os.IsNotExist(err) {
		return err
	}

	btTmp, err := stageTempFile(btTarget, btNew, btMode)
	if err != nil {
		return fmt.Errorf("failed to stage %s: %w", btPath, err)
	}
	btTmpLive := true
	defer func() {
		if btTmpLive {
			_ = os.Remove(btTmp)
		}
	}()

	rpTmp, err := stageTempFile(rpTarget, rpNew, rpMode)
	if err != nil {
		return fmt.Errorf("failed to stage %s: %w", rpPath, err)
	}
	rpTmpLive := true
	defer func() {
		if rpTmpLive {
			_ = os.Remove(rpTmp)
		}
	}()

	if err := renameFn(btTmp, btTarget); err != nil {
		return fmt.Errorf("failed to replace %s: %w", btPath, err)
	}
	btTmpLive = false

	if err := renameFn(rpTmp, rpTarget); err != nil {
		var restoreErr error
		if btExists {
			var restoreTmp string
			restoreTmp, restoreErr = stageTempFile(btTarget, btOld, btMode)
			if restoreErr == nil {
				if rerr := renameFn(restoreTmp, btTarget); rerr != nil {
					_ = os.Remove(restoreTmp)
					restoreErr = rerr
				}
			}
		} else {
			if rerr := os.Remove(btTarget); rerr != nil && !os.IsNotExist(rerr) {
				restoreErr = rerr
			}
		}
		if restoreErr != nil {
			return fmt.Errorf(
				"failed to replace %s (%v) and failed to restore %s (%v); re-run init to repair both files",
				rpPath, err, btPath, restoreErr,
			)
		}
		return fmt.Errorf("failed to replace %s (%w); restored %s to its previous contents", rpPath, err, btPath)
	}
	rpTmpLive = false
	return nil
}

type writeIfChangedCloser struct {
	path string
	mode os.FileMode
	buf  bytes.Buffer
}

func (w *writeIfChangedCloser) Write(p []byte) (int, error) {
	return w.buf.Write(p)
}

func (w *writeIfChangedCloser) Close() error {
	_, err := WriteIfChanged(w.path, w.buf.Bytes(), w.mode)
	return err
}

type hookOverrideFS struct {
	base      fs.FS
	overrides map[string][]byte
}

func (h hookOverrideFS) Open(name string) (fs.File, error) {
	return h.base.Open(name)
}

func (h hookOverrideFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(h.base, name)
}

func (h hookOverrideFS) ReadFile(name string) ([]byte, error) {
	if b, ok := h.overrides[path.Clean(name)]; ok {
		return b, nil
	}
	return fs.ReadFile(h.base, name)
}
