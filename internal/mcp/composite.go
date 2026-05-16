package mcp

import "context"

type CompositeProvider struct {
	providers []ToolProvider
}

func NewCompositeProvider(providers ...ToolProvider) *CompositeProvider {
	out := make([]ToolProvider, 0, len(providers))
	for _, provider := range providers {
		if provider != nil {
			out = append(out, provider)
		}
	}
	return &CompositeProvider{providers: out}
}

func (p *CompositeProvider) Definitions() []ToolDefinition {
	definitions := make([]ToolDefinition, 0)
	for _, provider := range p.providers {
		definitions = append(definitions, provider.Definitions()...)
	}
	return definitions
}

func (p *CompositeProvider) Execute(ctx context.Context, name string, args map[string]any) (map[string]any, bool, error) {
	for _, provider := range p.providers {
		result, isError, err := provider.Execute(ctx, name, args)
		if err == ErrUnknownTool {
			continue
		}
		return result, isError, err
	}
	return nil, false, ErrUnknownTool
}
