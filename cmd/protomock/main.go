package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/engine"
	"github.com/515xmmxl/ProtoMock/internal/openbrowser"
	"github.com/515xmmxl/ProtoMock/internal/version"
)

type serveOptions struct {
	configPath string
	host       string
	mockPort   int
	adminPort  int
	open       bool
}

func main() {
	// cobra 默认在 Windows 资源管理器双击时只打印提示并退出，这里关闭该保护以便双击直接启动服务
	cobra.MousetrapHelpText = ""
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	opts := &serveOptions{}
	cmd := &cobra.Command{
		Use:          "protomock",
		Short:        "ProtoMock - HTTP / WebSocket / SSE 协议模拟器",
		Long:         "ProtoMock 是本地优先的多协议模拟服务端：配置好路径与响应即可用 Postman、curl、浏览器等客户端直接调通，并提供内嵌 Web 管理台。",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runServe(opts)
		},
	}
	cmd.Flags().StringVarP(&opts.configPath, "config", "c", "", "配置文件路径（默认当前目录 protomock.yaml 或用户配置目录）")
	cmd.Flags().StringVar(&opts.host, "host", "", "监听地址（覆盖管理台与所有项目的监听地址）")
	cmd.Flags().IntVar(&opts.mockPort, "mock-port", 0, "模拟服务端口（覆盖首个项目的端口）")
	cmd.Flags().IntVar(&opts.adminPort, "admin-port", 0, "管理台端口（覆盖配置文件）")
	cmd.Flags().BoolVar(&opts.open, "open", true, "启动后自动打开浏览器管理台")
	cmd.AddCommand(newInitCmd(), newValidateCmd(), newVersionCmd())
	return cmd
}

func newValidateCmd() *cobra.Command {
	var path string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "校验配置文件是否合法（不启动服务）",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			cfgPath, err := resolveConfigPath(path)
			if err != nil {
				return err
			}
			if _, statErr := os.Stat(cfgPath); statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					return fmt.Errorf("配置文件不存在: %s", cfgPath)
				}
				return fmt.Errorf("读取配置文件 %s 失败: %w", cfgPath, statErr)
			}
			cfg, err := config.Load(cfgPath)
			if err != nil {
				return fmt.Errorf("配置校验失败: %w", err)
			}
			routes := 0
			mqttProjects := 0
			for i := range cfg.Projects {
				routes += len(cfg.Projects[i].Routes)
				if cfg.Projects[i].MQTT != nil && cfg.Projects[i].MQTT.Enabled {
					mqttProjects++
				}
			}
			fmt.Printf("配置校验通过: %s（项目 %d 个，路由 %d 条，启用 MQTT 的项目 %d 个）\n", cfgPath, len(cfg.Projects), routes, mqttProjects)
			return nil
		},
	}
	cmd.Flags().StringVarP(&path, "config", "c", "", "配置文件路径（默认当前目录 protomock.yaml 或用户配置目录）")
	return cmd
}

func newInitCmd() *cobra.Command {
	var path string
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "生成示例配置文件 protomock.yaml",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if _, err := os.Stat(path); err == nil && !force {
				return fmt.Errorf("配置文件已存在: %s（使用 --force 覆盖）", path)
			}
			if err := config.Save(path, config.Sample()); err != nil {
				return err
			}
			if err := config.WriteSampleFixtures(path); err != nil {
				return fmt.Errorf("生成示例数据文件失败: %w", err)
			}
			fmt.Printf("已生成示例配置与示例数据: %s（数据目录 fixtures/users.json）\n运行 protomock -c %s 启动服务\n", path, path)
			return nil
		},
	}
	cmd.Flags().StringVarP(&path, "config", "c", "protomock.yaml", "输出配置文件路径")
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已存在的文件")
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "显示版本号",
		Args:  cobra.NoArgs,
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Println("ProtoMock " + version.Version)
		},
	}
}

func runServe(opts *serveOptions) error {
	cfgPath, err := resolveConfigPath(opts.configPath)
	if err != nil {
		return err
	}
	cfg, err := loadOrCreateConfig(cfgPath)
	if err != nil {
		return err
	}
	if opts.host != "" {
		cfg.Admin.Host = opts.host
		for i := range cfg.Projects {
			cfg.Projects[i].Host = opts.host
		}
	}
	if opts.mockPort != 0 && len(cfg.Projects) > 0 {
		cfg.Projects[0].MockPort = opts.mockPort
	}
	if opts.adminPort != 0 {
		cfg.Admin.AdminPort = opts.adminPort
	}
	config.Normalize(cfg)
	if err := config.Validate(cfg); err != nil {
		return err
	}

	eng, err := engine.New(cfgPath, cfg, version.Version)
	if err != nil {
		return err
	}
	if err := eng.Start(); err != nil {
		return err
	}

	var projectLines strings.Builder
	projectLogs := make([]any, 0, len(cfg.Projects)*2)
	for _, project := range cfg.Projects {
		mockURL := eng.ProjectURL(project.ID)
		fmt.Fprintf(&projectLines, "  项目 %s: %s\n", project.Name, mockURL)
		projectLogs = append(projectLogs, project.Name, mockURL)
	}
	fmt.Printf("\nProtoMock 已启动\n  管理台:   %s\n%s  配置文件: %s\n按 Ctrl+C 停止\n\n", eng.AdminURL(), projectLines.String(), cfgPath)
	slog.Info("ProtoMock 已启动", append([]any{"version", version.Version, "admin", eng.AdminURL(), "config", cfgPath}, projectLogs...)...)
	for _, project := range cfg.Projects {
		if project.TLS.Enabled && project.TLS.CertFile == "" {
			slog.Info("已启用自动生成的自签证书（HTTPS/WSS），客户端需忽略证书校验", "project", project.Name)
		}
	}
	if opts.open {
		if err := openbrowser.Open(eng.AdminURL()); err != nil {
			slog.Debug("自动打开浏览器失败，请手动访问管理台地址", "err", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	slog.Info("正在停止 ProtoMock...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return eng.Stop(shutdownCtx)
}

func resolveConfigPath(flagPath string) (string, error) {
	if flagPath != "" {
		return flagPath, nil
	}
	if _, err := os.Stat("protomock.yaml"); err == nil {
		return "protomock.yaml", nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户配置目录: %w", err)
	}
	return filepath.Join(dir, "ProtoMock", "protomock.yaml"), nil
}

func loadOrCreateConfig(path string) (*config.Config, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := config.Sample()
			if saveErr := config.Save(path, cfg); saveErr != nil {
				return nil, fmt.Errorf("生成示例配置失败: %w", saveErr)
			}
			if fixtureErr := config.WriteSampleFixtures(path); fixtureErr != nil {
				return nil, fmt.Errorf("生成示例数据文件失败: %w", fixtureErr)
			}
			fmt.Printf("未找到配置文件，已生成示例配置与示例数据: %s\n", path)
			return cfg, nil
		}
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, fmt.Errorf("加载配置文件 %s 失败: %w", path, err)
	}
	return cfg, nil
}
