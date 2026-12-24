package core

import (
	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/utils"
)

func ReadConfig() (*models.Config, error) {
	config, err := loadStateOrDefault(
		resolvers.GetConfigPath(),
		func() models.Config { return *models.NewConfig() },
		"Failed to parse config.json, using defaults",
	)
	if err != nil {
		return nil, err
	}

	if config.Targets == nil {
		config.Targets = models.GetDefaultTargets()
	}

	return &config, nil
}

func WriteConfig(config *models.Config) error {
	return utils.WriteJson(resolvers.GetConfigPath(), config)
}

func InitConfig() (*models.Config, error) {
	configPath := resolvers.GetConfigPath()

	if !utils.PathExists(configPath) {
		config := models.NewConfig()
		err := WriteConfig(config)
		return config, err
	}

	return ReadConfig()
}
