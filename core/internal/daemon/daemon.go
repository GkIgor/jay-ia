package daemon

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GkIgor/jay-ia/core/internal/api"
	"github.com/GkIgor/jay-ia/core/internal/ipc"
	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/internal/chatgpt"
)

type Repositories struct {
	RegRepo      *storage.RegistrationRepository
	RuleRepo     *storage.SharedRuleRepository
	ChatRepo     *storage.ChatRepository
	MsgRepo      *storage.MessageRepository
	ToolRepo     *storage.ToolRepository
	MemoryRepo   *storage.MemoryRepository
	ReminderRepo *storage.ReminderRepository
}

type Services struct {
	RegSvc       *service.RegistrationService
	ChatSvc      *service.ChatService
	MsgSvc       *service.MessageService
	ToolSvc      *service.ToolService
	ProcessorSvc *service.ProcessorService
	MemorySvc    *service.MemoryService
	LocalTools   *tools.ToolBus
	Evaluator    *permission.Evaluator
}

type Daemon struct {
	engine    *storage.StorageEngine
	router    *api.Router
	server    *ipc.Server
	ctx       context.Context
	cancelCtx context.CancelFunc
	stopOnce  sync.Once
	stopped   chan struct{}
	stopErr   error
}

const shutdownTimeout = 5 * time.Second

func New() (*Daemon, error) {
	dbPath := resolveDatabasePath()
	return NewDaemon(dbPath)
}

func NewDaemon(dbPath string) (*Daemon, error) {
	return newDaemon(dbPath, buildLLMClient)
}

func newDaemon(dbPath string, newLLMClient func() (llm.Client, error)) (*Daemon, error) {
	return newDaemonWithClock(dbPath, newLLMClient, time.Now)
}

func newDaemonWithClock(dbPath string, newLLMClient func() (llm.Client, error), now func() time.Time) (_ *Daemon, err error) {
	router := api.NewRouter()
	server, err := ipc.NewRawServer(router.Dispatch)
	if err != nil {
		return nil, fmt.Errorf("daemon: failed to reserve IPC socket: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, server.Close())
		}
	}()

	engine, err := buildStorage(dbPath)
	if err != nil {
		return nil, fmt.Errorf("daemon: failed to initialize database: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, engine.Close())
		}
	}()

	repos, err := buildRepositories(engine.DB())
	if err != nil {
		return nil, fmt.Errorf("daemon: failed to initialize repositories: %w", err)
	}

	llmClient, err := newLLMClient()
	if err != nil {
		return nil, fmt.Errorf("daemon: failed to initialize LLM provider: %w", err)
	}

	services, err := buildServices(repos, llmClient, now)
	if err != nil {
		return nil, fmt.Errorf("daemon: failed to initialize services: %w", err)
	}

	if err := registerHandlers(router, services); err != nil {
		return nil, fmt.Errorf("daemon: failed to register RPC routes: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	return &Daemon{
		engine:    engine,
		router:    router,
		server:    server,
		ctx:       ctx,
		cancelCtx: cancel,
		stopped:   make(chan struct{}),
	}, nil
}

func (d *Daemon) Start() error {
	log.Println("Starting the Jay Core daemon.")
	runCtx, stopSignals := signal.NotifyContext(d.ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	if err := d.server.Start(); err != nil {
		return errors.Join(fmt.Errorf("daemon: failed to start IPC socket server: %w", err), d.Stop())
	}

	log.Println("The Jay Core daemon is ready for IPC requests.")
	<-runCtx.Done()
	return d.Stop()
}

func (d *Daemon) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return d.Shutdown(ctx)
}

func (d *Daemon) Shutdown(ctx context.Context) error {
	d.stopOnce.Do(func() {
		d.cancelCtx()
		go func() {
			log.Println("Stopping the Jay Core daemon.")
			serverErr := d.server.Close()
			d.stopErr = errors.Join(serverErr, d.engine.Close())
			close(d.stopped)
		}()
	})

	select {
	case <-d.stopped:
		return d.stopErr
	case <-ctx.Done():
		return fmt.Errorf("daemon: waiting for shutdown: %w", ctx.Err())
	}
}

func (d *Daemon) Router() *api.Router {
	return d.router
}

func buildStorage(dbPath string) (*storage.StorageEngine, error) {
	cfg := storage.Config{
		DatabasePath: dbPath,
	}
	engine, err := storage.NewStorageEngine(cfg)
	if err != nil {
		return nil, err
	}
	if err := engine.Open(); err != nil {
		return nil, err
	}

	migrator, err := storage.NewMigrationEngine(engine.DB())
	if err != nil {
		_ = engine.Close()
		return nil, err
	}
	if err := migrator.Run(); err != nil {
		_ = engine.Close()
		return nil, err
	}

	return engine, nil
}

func buildRepositories(db *sql.DB) (*Repositories, error) {
	regRepo, err := storage.NewRegistrationRepository(db)
	if err != nil {
		return nil, err
	}

	ruleRepo, err := storage.NewSharedRuleRepository(db)
	if err != nil {
		return nil, err
	}
	chatRepo, err := storage.NewChatRepository(db)
	if err != nil {
		return nil, err
	}
	msgRepo, err := storage.NewMessageRepository(db)
	if err != nil {
		return nil, err
	}

	toolRepo, err := storage.NewToolRepository(db)
	if err != nil {
		return nil, err
	}
	memoryRepo, err := storage.NewMemoryRepository(db)
	if err != nil {
		return nil, err
	}
	reminderRepo, err := storage.NewReminderRepository(db)
	if err != nil {
		return nil, err
	}

	return &Repositories{
		RegRepo:      regRepo,
		RuleRepo:     ruleRepo,
		ChatRepo:     chatRepo,
		MsgRepo:      msgRepo,
		ToolRepo:     toolRepo,
		MemoryRepo:   memoryRepo,
		ReminderRepo: reminderRepo,
	}, nil
}

func buildLLMClient() (llm.Client, error) {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROVIDER")))
	apiKey := ""
	model := ""

	if provider == "" {
		if os.Getenv("OPENROUTER_API_KEY") != "" {
			provider = "openrouter"
		} else if os.Getenv("GEMINI_API_KEY") != "" {
			provider = "gemini"
		} else {
			provider = "mock"
		}
	}

	switch provider {
	case "openrouter":
		apiKey = os.Getenv("OPENROUTER_API_KEY")
		model = os.Getenv("OPENROUTER_MODEL")
	case "gemini":
		apiKey = os.Getenv("GEMINI_API_KEY")
	case "chatgpt":
		if err := chatgpt.RequirePrivateRuntime(); err != nil {
			return nil, err
		}
		model = strings.TrimSpace(os.Getenv("CHATGPT_MODEL"))
	case "mock":
		log.Println("WARNING: LLM provider is set to 'mock'.")
	default:
		return nil, fmt.Errorf("unknown or invalid LLM provider '%s'", provider)
	}

	return llm.NewClient(llm.Config{
		Provider: provider,
		APIKey:   apiKey,
		Model:    model,
	})
}

func buildServices(repos *Repositories, llmClient llm.Client, now func() time.Time) (*Services, error) {
	evaluator := permission.NewEvaluator()

	regSvc, err := service.NewRegistrationService(repos.RegRepo, repos.RuleRepo, evaluator)
	if err != nil {
		return nil, err
	}

	chatSvc, err := service.NewChatService(repos.ChatRepo, repos.RegRepo, repos.RuleRepo, evaluator)
	if err != nil {
		return nil, err
	}

	msgSvc, err := service.NewMessageService(repos.MsgRepo, repos.ChatRepo, repos.RuleRepo, evaluator)
	if err != nil {
		return nil, err
	}

	toolSvc, err := service.NewToolService(repos.ToolRepo, repos.RuleRepo, evaluator)
	if err != nil {
		return nil, err
	}

	memorySvc := service.NewMemoryService(repos.MemoryRepo)
	reminders := service.NewReminderService(repos.ReminderRepo, now)
	localNative := tools.NewNativeProvider()
	memorySvc.RegisterLocalTools(localNative)
	reminders.RegisterLocalTools(localNative)
	localTools := tools.NewToolBus()
	localTools.RegisterProvider(localNative)
	procSvc, err := service.NewProcessorService(repos.MsgRepo, repos.ChatRepo, repos.ToolRepo, repos.RegRepo, repos.RuleRepo, evaluator, llmClient, memorySvc)
	if err != nil {
		return nil, err
	}

	if owner := strings.TrimSpace(os.Getenv("JAY_CHATGPT_FIXTURE_OWNER")); owner != "" {
		if _, ok := llmClient.(*llm.ChatGPTClient); ok {
			limit := service.DefaultFixtureToolLimit
			if configured := os.Getenv("JAY_CHATGPT_FIXTURE_MAX_CALLS"); configured != "" {
				limit, err = strconv.Atoi(configured)
				if err != nil || limit < 1 || limit > service.MaxFixtureToolLimit {
					return nil, fmt.Errorf("JAY_CHATGPT_FIXTURE_MAX_CALLS must be an integer between 1 and %d", service.MaxFixtureToolLimit)
				}
			}

			fixture, err := tools.NewReadOnlyFixture()
			if err != nil {
				return nil, err
			}
			native := tools.NewNativeProvider()
			native.RegisterTool(fixture)
			projects, err := tools.NewProjectFixtureTools()
			if err != nil {
				return nil, err
			}
			for _, tool := range projects {
				native.RegisterTool(tool)
			}

			bus := tools.NewToolBus()
			bus.RegisterProvider(native)
			if err := procSvc.EnableReadOnlyToolFixture(owner, bus, limit); err != nil {
				return nil, err
			}
		}
	}

	if owner := strings.TrimSpace(os.Getenv("JAY_CHATGPT_FEEDBACK_OWNER")); owner != "" {
		if _, ok := llmClient.(*llm.ChatGPTClient); ok {
			native := tools.NewNativeProvider()
			native.RegisterTool(tools.NewSuggestTool(owner))
			bus := tools.NewToolBus()
			bus.RegisterProvider(native)
			procSvc.EnableToolFeedback(owner, bus)
		}
	}

	return &Services{
		RegSvc:       regSvc,
		ChatSvc:      chatSvc,
		MsgSvc:       msgSvc,
		ToolSvc:      toolSvc,
		ProcessorSvc: procSvc,
		MemorySvc:    memorySvc,
		LocalTools:   localTools,
		Evaluator:    evaluator,
	}, nil
}

func registerHandlers(router *api.Router, services *Services) error {
	regHandler, err := api.NewRegistrationHandler(services.RegSvc)
	if err != nil {
		return err
	}
	regHandler.RegisterRoutes(router)

	chatHandler, err := api.NewChatHandler(services.ChatSvc)
	if err != nil {
		return err
	}
	chatHandler.RegisterRoutes(router)

	msgHandler, err := api.NewMessageHandler(services.MsgSvc, services.MemorySvc)
	if err != nil {
		return err
	}
	msgHandler.RegisterRoutes(router)

	toolHandler, err := api.NewToolHandler(services.ToolSvc)
	if err != nil {
		return err
	}
	toolHandler.RegisterRoutes(router)

	procHandler, err := api.NewProcessorHandler(services.ProcessorSvc)
	if err != nil {
		return err
	}
	procHandler.RegisterRoutes(router)
	api.NewMemoryHandler(services.MemorySvc, services.RegSvc, services.LocalTools).RegisterRoutes(router)
	api.RegisterReminderRoutes(router, services.RegSvc, services.LocalTools)

	return nil
}

func resolveDatabasePath() string {
	if dbEnv := os.Getenv("JAY_DB_PATH"); dbEnv != "" {
		return dbEnv
	}

	if xdgData := os.Getenv("XDG_DATA_HOME"); xdgData != "" {
		return filepath.Join(xdgData, "jay", "jay.db")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "./jay.db"
	}
	return filepath.Join(home, ".jay", "jay.db")
}
